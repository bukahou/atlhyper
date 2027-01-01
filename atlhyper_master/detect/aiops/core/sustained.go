// sustained.go 「持续变差」（detect/aiops/sustained）在引擎里的一环：每份快照给它各服务的统计与周围的情况，
// 把比平时差得多、一直没好的直接交给状态机。不经风险评分：一个服务变慢，不让每个调用它的都跟着开一起
package core

import (
	"context"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/detect/aiops/sustained"
	"AtlHyper/atlhyper_master/detect/datagap/telemetrygap"
	"AtlHyper/atlhyper_master/intake/clockdiff"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/subject"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// sustainedOpensAt 「持续变差」已经连着看了十分钟：当场开；升级（通知人）照旧再看 5 分钟是不是还没好
const sustainedOpensAt = 0.5

// SetServiceHours 见 aiops.Engine
func (e *engine) SetServiceHours(src aiops.ServiceHourReader) {
	e.sustained = sustained.NewTracker(src)
}

// observeSustained 这一份快照里在持续变差的；开关关着时只留已有进行中事件的对象（那一起照常走完）
func (e *engine) observeSustained(clusterID string, snap *cluster.ClusterSnapshot, graph *aiops.DependencyGraph, targets correlator.ServiceTargets,
	telemetry telemetrygap.State, keepOpen func(entityKey string) bool) []sustained.Finding {
	if e.sustained == nil || e.sm == nil {
		return nil
	}
	now := e.clockNow()
	found := e.sustained.Observe(sustained.Round{
		ClusterID: clusterID, At: now.Truncate(time.Second), Shift: clockdiff.Shift(snap.FetchedAt, now), OTel: snap.OTel,
		ServicesStale: telemetry.Broken || staleSignal(snap.OTel, cluster.OTelSignalAPMServices),
		LogsStale:     telemetry.Broken || staleSignal(snap.OTel, cluster.OTelSignalLogs),
		Around:        e.aroundServices(clusterID, snap, graph, targets),
	})
	e.saveEndedUsuals(clusterID)
	if !e.detectorOn(model.DetectorSustained) {
		found = slices.DeleteFunc(found, func(f sustained.Finding) bool { return !keepOpen(f.Entity) })
	}
	return found
}

// TracesKept 这个集群的链路只剩平时的几成；没有这回事时 ok 为假。满足 notify/notifier/source.TraceShareReader
func (e *engine) TracesKept(clusterID string) (aiops.TracesKept, bool) {
	return e.sustained.TracesKept(clusterID)
}

func staleSignal(otel *cluster.OTelSnapshot, signal string) bool {
	return otel != nil && slices.ContainsFunc(otel.StaleSignals, func(k cluster.StaleKind) bool { return k.Kind == signal })
}

// overlaySustained 把每一条接到它对象的主体风险上
func overlaySustained(subjectRisks map[string]*aiops.SubjectRisk, subjects map[string]string, worse []sustained.Finding) {
	for _, f := range worse {
		key := f.Entity
		if s, ok := subjects[key]; ok {
			key = s
		}
		usual := f.Usual
		raiseSubject(subjectRisks, key, raised{risk: f.Risk, confirmed: min(f.Risk, sustainedOpensAt), since: f.Since, held: f.Held,
			signal: aiops.RiskSignal{Metric: f.Kind.Metric(), Score: f.Risk, Detail: f.Detail, ModelDetail: f.ModelDetail, Reason: f.Reason, Usual: &usual, OwnFault: f.OwnFault}})
	}
}

// cacheAnomalies 记下这一轮的异常（风险详情、归并用）：评分的那些，加上在持续变差的
func (e *engine) cacheAnomalies(clusterID string, results []*aiops.AnomalyResult, worse []sustained.Finding) {
	all := slices.Clip(results)
	for _, f := range worse {
		baseline, now := 0.0, 0.0
		if f.Usual.Now != nil {
			now = *f.Usual.Now
		}
		for _, v := range []*float64{f.Usual.SameTime, f.Usual.Earlier} {
			if v != nil {
				baseline = max(baseline, *v)
			}
		}
		all = append(all, &aiops.AnomalyResult{EntityKey: f.Entity, MetricName: f.Kind.Metric(), CurrentValue: now, Baseline: baseline, Score: f.Risk,
			IsAnomaly: true, DetectedAt: f.Since.Unix(), Detail: f.Detail, ModelDetail: f.ModelDetail, Reason: f.Reason})
	}
	e.anomalyMu.Lock()
	defer e.anomalyMu.Unlock()
	e.anomalyCache[clusterID] = all
}

// aroundServices 服务周围的情况：依赖图上的调用（一个请求调用几次取自拓扑）、背后的 Pod、别处进行中的事件
func (e *engine) aroundServices(clusterID string, snap *cluster.ClusterSnapshot, graph *aiops.DependencyGraph, targets correlator.ServiceTargets) sustained.Around {
	perRequest := callsPerRequest(snap.OTel, targets)
	around := sustained.Around{EntityOf: targets.TargetOf}
	pods := map[string][]string{}
	for _, edge := range e.corr.GetGraph(clusterID).Edges {
		switch edge.Type {
		case "calls", "routes_to":
			around.Calls = append(around.Calls, sustained.Call{From: edge.From, To: edge.To, PerRequest: perRequest[[2]string{edge.From, edge.To}]})
		case "selects":
			pods[edge.From] = append(pods[edge.From], edge.To)
		}
	}
	byKey := make(map[string]*cluster.Pod, len(snap.Pods))
	for i := range snap.Pods {
		p := &snap.Pods[i]
		byKey[aiops.EntityKey(p.Summary.Namespace, "pod", p.Summary.Name)] = p
	}
	subjects := subject.ResolveSubjects(snap)
	stopped := e.behind.observe(clusterID, snap, pods, subjects, e.clockNow())
	podless := e.behind.withoutPods(clusterID, stopped, subjects)
	around.NoneReady = func(entity string) bool {
		any := podless[entity]
		for _, key := range pods[entity] {
			if p := byKey[key]; p != nil {
				if any = true; p.IsReady() {
					return false
				}
			}
		}
		return any
	}
	around.Stopped = func(entity string) bool { return stopped[entity] }
	onQuiet := map[string]bool{}
	if snap.OTel != nil {
		for _, s := range snap.OTel.OutsideServices {
			if s.MachineQuiet {
				onQuiet[targets.TargetOf(aiops.ServiceKey(s.Namespace, s.Name, s.Environment))] = true
			}
		}
	}
	around.OnQuietMachine = func(entity string) bool { return onQuiet[entity] }
	around.NewPods = func(entity string, from, to time.Time) bool {
		return slices.ContainsFunc(pods[entity], func(key string) bool {
			p := byKey[key]
			return p != nil && p.Summary.CreatedAt.After(from) && !p.Summary.CreatedAt.After(to)
		})
	}
	troubled := map[string]bool{}
	for _, en := range e.sm.ActiveIncidents(clusterID) {
		troubled[en.SubjectKey] = true
	}
	for _, inc := range e.external.list(clusterID) {
		troubled[inc.subjectKey] = true
	}
	around.Troubled = func(entity string) bool { return troubled[entity] }
	return around
}

// callsPerRequest 调用方的一个请求平均调用几次被调用方：拓扑里 15 分钟的调用次数除以调用方的请求数
func callsPerRequest(otel *cluster.OTelSnapshot, targets correlator.ServiceTargets) map[[2]string]float64 {
	if otel == nil || otel.APMTopology == nil {
		return nil
	}
	requests := map[string]float64{}
	for i := range otel.APMServices {
		s := &otel.APMServices[i]
		requests[apm.ServiceNodeID(s.Namespace, s.Name, s.Environment)] = float64(s.SpanCount)
	}
	entity := func(nodeID string) string { // 被调用的那个可能一个请求都没接到，不在服务清单里：按拓扑里的编号拆
		ns, name, ok := strings.Cut(nodeID, "/")
		if !ok {
			return ""
		}
		service, env := apm.DecodeServiceName(name)
		return targets.TargetOf(aiops.ServiceKey(ns, service, env))
	}
	out := map[[2]string]float64{}
	for _, edge := range otel.APMTopology.Edges {
		if from, to := entity(edge.Source), entity(edge.Target); from != "" && to != "" && requests[edge.Source] > 0 {
			out[[2]string{from, to}] += float64(edge.CallCount) / requests[edge.Source]
		}
	}
	return out
}

// resumeSustained 主控启动：进行中的事件里还在持续变差的那几种放回去，照样和出事之前的平时比（出事的那几个小时不当平时）
func (e *engine) resumeSustained(ctx context.Context, inc *aiops.Incident, since time.Time) {
	if e.sustained == nil || inc.State == aiops.StateRecovery {
		return
	}
	signals, err := e.incidentStore.MemberSignals(ctx, inc.ID)
	if err != nil {
		log.Warn("读事件的信号失败，持续变差的从头看起", "incident", inc.ID, "err", err)
		return
	}
	var newest time.Time
	for _, s := range signals {
		if s.LastSeen.After(newest) {
			newest = s.LastSeen
		}
	}
	for _, s := range signals {
		if newest.Sub(s.LastSeen) <= 2*signalRecordInterval { // 早就不在了的不放回
			e.sustained.Resume(inc.ClusterID, s.EntityKey, s.Metric, s.Usual, since)
		}
	}
}
