package actions

import (
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// 服务指标条件的业务参数（后端定，随条件下发）
const (
	// minServiceSamples 判定窗口里至少要多少个请求才判延迟 / 错误率（与基线学 P99 的门槛同一个）
	minServiceSamples = aiops.MinServiceRequests
)

// 事件里哪些信号算「延迟异常」「错误率异常」（AIOps 的指标名与告警条件的指标名）：成功条件与「慢而 CPU 不高」的抓剖析建议共用
var (
	latencySignals   = []string{"apm_high_p99_latency", "apm_p99_latency", "avg_latency", "service.p95"}
	errorRateSignals = []string{"apm_high_error_rate", "apm_error_rate", "error_rate"}
)

// defaultCriteria 改一个工作负载后都有的两条：副本全部可用（DaemonSet 按应调度的个数）、观察期内没有容器被终止过
func defaultCriteria(c model.PlanChange) []model.PlanCriterion {
	key := c.EntityKey()
	return []model.PlanCriterion{
		{Metric: model.CriterionAvailable, EntityKey: key, Op: "gte", Value: 1, Source: model.CriterionSourceDefault},
		{Metric: model.CriterionRestarts, EntityKey: key, Op: "lte", Value: 0, Source: model.CriterionSourceDefault},
	}
}

// criteriaFor 方案的成功条件（与条件的说明）：默认两条，再按方案挂的事件里出过的信号加：
//   - 对象的 Pod 在事件开始后有容器因内存超限被终止（快照的结构化字段）→ 不再被 OOM 杀；
//   - 对象对应的链路服务出过延迟 / 错误率信号 → P99 / 错误率回到平时上沿（AIOps 基线 EMA + kσ，与异常检测同一个 k）；
//     基线还在冷启动、或认不出对象对应的服务时不加，写明原因。
//
// 不挂事件的（容量页、手动）：改内存的加「不再被 OOM 杀」
func (s *PlanService) criteriaFor(ctx context.Context, p *model.ActionPlan, snap *cluster.ClusterSnapshot) ([]model.PlanCriterion, string, error) {
	out := defaultCriteria(p.Change)
	key := p.Change.EntityKey()
	oom := model.PlanCriterion{Metric: model.CriterionOOMKills, EntityKey: key, Op: "eq", Value: 0}
	if p.IncidentID == "" {
		if changesMemory(p.Change) {
			oom.Source = model.CriterionSourceChange
			out = append(out, oom)
		}
		return out, "", nil
	}
	inc, err := s.incidents.GetByID(ctx, p.IncidentID)
	if err != nil {
		return nil, "", fmt.Errorf("读方案挂的事件: %w", err)
	}
	if inc == nil {
		return out, "", nil
	}
	if snap != nil && oomKilledSince(snap, p.Change.Target, inc.StartedAt) {
		oom.Source = model.CriterionSourceIncident
		out = append(out, oom)
	}
	if s.src.Signals == nil {
		return out, "", nil
	}
	signals, err := s.src.Signals.GetSignals(ctx, p.IncidentID)
	if err != nil {
		return nil, "", fmt.Errorf("读事件 %s 的信号: %w", p.IncidentID, err)
	}
	var traced []serviceresolve.TracedIdentity // 改动对象（K8s 命名空间里的工作负载）背后的链路服务，按 K8s 落点反查
	if snap != nil {
		traced = serviceresolve.Of(snap).TracedIdentitiesOf(p.Change.Target.Namespace, p.Change.Target.Kind, p.Change.Target.Name)
	}
	type want struct{ latency, errors bool }
	wants := map[int]*want{} // traced 的下标 → 出过哪类信号
	sawServiceSignal := false
	for _, sig := range signals {
		id, ok := aiops.ParseServiceKey(sig.EntityKey)
		isLatency, isErrors := slices.Contains(latencySignals, sig.Metric), slices.Contains(errorRateSignals, sig.Metric)
		if !ok || (!isLatency && !isErrors) {
			continue
		}
		sawServiceSignal = true
		i := slices.IndexFunc(traced, func(t serviceresolve.TracedIdentity) bool { return sameService(t, id) })
		if i < 0 {
			continue
		}
		w := wants[i]
		if w == nil {
			w = &want{}
			wants[i] = w
		}
		w.latency, w.errors = w.latency || isLatency, w.errors || isErrors
	}
	if len(wants) == 0 {
		if sawServiceSignal && len(traced) == 0 {
			return out, model.CriteriaNoteNoService, nil
		}
		return out, "", nil
	}
	note := ""
	for i, t := range traced {
		w := wants[i]
		if w == nil {
			continue
		}
		entity := tracedServiceKey(snap, t, p.Change.Target.Namespace)
		for _, m := range []struct {
			on               bool
			criterion, state string
		}{{w.latency, model.CriterionServiceP99, "apm_p99_latency"}, {w.errors, model.CriterionServiceErrorRate, "apm_error_rate"}} {
			if !m.on {
				continue
			}
			base, upper, ok := s.usualUpper(p.ClusterID, entity, m.state)
			if !ok {
				note = model.CriteriaNoteBaselineCold
				continue
			}
			out = append(out, model.PlanCriterion{Metric: m.criterion, EntityKey: entity, Op: "lte", Value: upper, Source: model.CriterionSourceIncident,
				Service: t.Name, Baseline: base, MinSamples: minServiceSamples})
		}
	}
	return out, note, nil
}

// usualUpper 一个服务指标的平时值与平时上沿（aiops.UsualRangeOf：EMA + k·σ，k 与异常检测同一个，σ 有下限；
// 与服务详情「平时的范围」同一个算法）；没有基线或还在冷启动时 ok = false
func (s *PlanService) usualUpper(clusterID, entityKey, metric string) (base, upper float64, ok bool) {
	if s.src.Baselines == nil {
		return 0, 0, false
	}
	b := s.src.Baselines.GetBaseline(clusterID, entityKey)
	if b == nil {
		return 0, 0, false
	}
	for _, st := range b.States {
		if st == nil || st.MetricName != metric {
			continue
		}
		r := aiops.UsualRangeOf(st)
		if r.Learning {
			continue
		}
		switch metric {
		case "apm_p99_latency":
			return r.EMA, math.Ceil(r.High), true
		default:
			return r.EMA, math.Round(r.High*1e4) / 1e4, true
		}
	}
	return 0, 0, false
}

// changesMemory 这个改动改不改内存（requests 或 limits 里带 memory）
func changesMemory(c model.PlanChange) bool {
	if c.Kind != model.ChangeSetResources {
		return false
	}
	_, req := c.Requests["memory"]
	_, lim := c.Limits["memory"]
	return req || lim
}

// oomKilledSince 对象的 Pod 里有没有容器在 since 之后因内存超限被终止（快照的 LastTerminationReason，结构化字段）
func oomKilledSince(snap *cluster.ClusterSnapshot, t model.PlanTarget, since time.Time) bool {
	return countTerminations(snap, t, since, oomKilledReason) > 0
}

// oomKilledReason K8s 写在容器上次终止原因里的「内存超限被终止」
const oomKilledReason = "OOMKilled"

// countTerminations 对象的 Pod 里在 since 之后被终止过的容器数；reason 非空时只数这个原因的
func countTerminations(snap *cluster.ClusterSnapshot, t model.PlanTarget, since time.Time, reason string) int {
	pods, _ := serviceresolve.Of(snap).PodsOwnedBy(t.Namespace, t.Kind, t.Name)
	n := 0
	for _, p := range pods {
		for _, c := range p.Containers {
			if reason != "" && c.LastTerminationReason != reason {
				continue
			}
			if at, err := time.Parse(time.RFC3339, c.LastTerminationTime); err == nil && !at.Before(since) {
				n++
			}
		}
	}
	return n
}

// sameService 信号的服务实体是不是这个链路服务：命名空间与服务名相同，环境两边都知道时也相同
// （环境进键之前开的事件的信号不带环境，认这个命名空间与服务名的各环境）
func sameService(t serviceresolve.TracedIdentity, id aiops.ServiceID) bool {
	return t.Namespace == id.Namespace && t.Name == id.Name && (t.Env == "" || id.Env == "" || t.Env == id.Env)
}

// tracedServiceKey 链路服务的实体键（与引擎并实体同一条，见 ServiceKeyIndex.K8sServiceKey）：反查认出了环境就用它；
// 否则按快照的服务清单认（这一轮只有一个环境时就是它，几个时按 K8s 落点认，认不准时不带环境）
func tracedServiceKey(snap *cluster.ClusterSnapshot, t serviceresolve.TracedIdentity, k8sNamespace string) string {
	if t.Env != "" {
		return aiops.ServiceKey(t.Namespace, t.Name, t.Env)
	}
	return aiops.ServiceKeyIndexOf(snap.OTel).ResolveAt(t.Namespace, t.Name, k8sNamespace).Key()
}
