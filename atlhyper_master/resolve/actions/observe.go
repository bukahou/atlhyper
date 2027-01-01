package actions

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// noDataGrace 观察期满后读不到快照时最多再等多久（Master 刚重启时快照要等 Agent 推上来）
const noDataGrace = 10 * time.Minute

// window 一段观察：从哪一刻起、标记步（滚动完成、等控制器）写在哪个状态名下
type window struct {
	status string
	start  time.Time
}

// verdict 一段观察这一轮的结论
type verdict int

const (
	verdictWaiting  verdict = iota // 还要等
	verdictMet                     // 全部达标
	verdictNotMet                  // 有没达标的
	verdictUnjudged                // 没法判，原因在 code
)

// observation observe 的结果
type observation struct {
	verdict verdict
	code    string
	// unmet 没达标或没法判的条件（整份数据都不能用时为空）
	unmet []model.PlanCriterionResult
	// snap 下结论用的快照
	snap *cluster.ClusterSnapshot
	// graceOver 期满又顺延完了：再读不到数据就不等了
	graceOver bool
}

func unjudged(code string, unmet []model.PlanCriterionResult) observation {
	return observation{verdict: verdictUnjudged, code: code, unmet: unmet}
}

// observe 按方案的成功条件判一轮：只增不减的条件（重启、内存超限，从这一段的起点起数）随时可判没达标；其余期满才判。
// 有服务指标条件时先等滚动完成（记一步），从那一刻起盯 WatchSeconds，期满时按「滚动完成到期满」经 Agent 现查一次服务指标；
// 起点之后 WatchSeconds 内一直没滚动完 → 按期满判（可用副本没达标）。
// 这一轮没有能拿来判的数据（见 judgeable）或读不到服务指标时不判，期满后最多顺延 noDataGrace；服务指标请求太少记「数据不够」。
// 控制器还没处理到新配置的那几轮同样不判（见 awaitController）
func (s *PlanService) observe(plan *model.ActionPlan, w window, now time.Time) observation {
	watch := time.Duration(plan.WatchSeconds) * time.Second
	start, from := watchSpan(plan, w)
	rolloutDone := markerAt(plan, w, model.PlanCodeRolloutDone)
	graceOver := now.Sub(from) >= watch+noDataGrace
	snap, err := s.snaps.GetSnapshot(plan.ClusterID)
	if err != nil {
		snap = nil
	}
	// 读不到、太旧、或对象那一类这一轮没采到：在不在、滚没滚完、副本与模板都不能认
	if !judgeable(snap, now, plan.Change.Target) {
		if graceOver {
			return unjudged(model.PlanCodeNoData, nil)
		}
		return observation{}
	}
	// 同名删掉重建了：现在这个对象上的滚动、副本、指标都说明不了这次改动，停下等人看
	if targetReplaced(plan, snap) {
		return unjudged(model.PlanCodeTargetReplaced, nil)
	}
	switch behind, justCaughtUp := s.awaitController(plan, w, snap, rolloutDone); {
	case behind && graceOver:
		return unjudged(model.PlanCodeControllerBehind, nil)
	case behind, justCaughtUp:
		return observation{}
	}
	// 滚动完成不论从哪起盯都记一步：之后才建的 Pod 是被删掉重建的（重启、内存超限看不全）；从滚动完成起盯的从这一刻起算
	if rolloutDone.IsZero() && freshSince(snap, start) && rolledOut(snap, plan.Change) {
		s.mark(plan, w, model.PlanCodeRolloutDone)
		if plan.WatchFrom == model.WatchFromRolloutDone {
			return observation{}
		}
		rolloutDone = now
	}
	due := now.Sub(from) >= watch
	var service map[readingKey]Reading
	if due && !rolloutDone.IsZero() { // 滚动完成过才有判定窗口（可能与进入观察落在同一秒，不能比时刻）
		service = s.readServiceCriteria(plan, from, now)
	}
	outcome, unmet, missing := evaluate(snap, plan.Change, plan.Criteria, start, rolloutDone, due, service)
	o := observation{unmet: unmet, snap: snap, graceOver: graceOver}
	switch {
	case missing:
		return unjudged(model.PlanCodeTargetMissing, nil)
	case outcome == OutcomeMet:
		o.verdict = verdictMet
	case outcome == OutcomeNotMet:
		o.verdict = verdictNotMet
	case outcome == OutcomeTooFew:
		return unjudged(model.PlanCodeTooFewRequests, unmet)
	case outcome == OutcomeNoData && graceOver:
		return unjudged(model.PlanCodeNoData, unmet)
	case outcome == OutcomePartial && graceOver:
		return unjudged(model.PlanCodePodsRebuilt, unmet)
	}
	return o
}

// awaitController K8s 的控制器还没处理到对象现在的设定（generation 比 observedGeneration 新）时 behind = true：
// 副本与就绪数还是改动之前的，这一轮不作数。滚动完成之前遇到时记一步「在等」，处理到了再记一步、从那一刻起重新盯满观察期
// （justCaughtUp：下一轮起按新的起点判。否则刚开始滚动就到期，会把还没起来的副本当成没达标）；滚动完成之后设定又变过的那几轮只是不判，不重新计时。
// 旧版 Agent 不报 generation，分不出处理到没有，照旧判
func (s *PlanService) awaitController(plan *model.ActionPlan, w window, snap *cluster.ClusterSnapshot, rolloutDone time.Time) (behind, justCaughtUp bool) {
	t := plan.Change.Target
	obj := findWorkload(snap, t.Kind, t.Namespace, t.Name)
	behind = obj != nil && !cluster.GenerationObserved(obj.generation, obj.observedGeneration)
	awaited, caughtUp := markerAt(plan, w, model.PlanCodeAwaitingController), markerAt(plan, w, model.PlanCodeControllerCaughtUp)
	restartable := rolloutDone.IsZero() && caughtUp.IsZero()
	switch {
	case behind && restartable && awaited.IsZero():
		s.mark(plan, w, model.PlanCodeAwaitingController)
	case !behind && restartable && !awaited.IsZero() && obj != nil:
		s.mark(plan, w, model.PlanCodeControllerCaughtUp)
		return false, true
	}
	return behind, false
}

// mark 记一个标记步：状态不变，只留下时刻与说明代码
func (s *PlanService) mark(plan *model.ActionPlan, w window, code string) {
	s.transition(plan.ID, w.status, w.status, actorSystem, "", code)
}

// markerAt 这一段观察里标记步 code 最后一次记下的时刻；没有为零值
func markerAt(plan *model.ActionPlan, w window, code string) time.Time {
	var at time.Time
	for _, st := range plan.Steps {
		if st.Status == w.status && st.Code == code {
			if t, err := time.Parse(time.RFC3339, st.At); err == nil && !t.Before(w.start) {
				at = t
			}
		}
	}
	return at
}

// watchStart 进入观察的时刻（最后一次进入 watching 的那一步；标记步不算）：重启与内存超限从这一刻起数
func watchStart(plan *model.ActionPlan) time.Time {
	st := watchEntryStep(plan)
	if st == nil {
		return time.Time{}
	}
	at, err := time.Parse(time.RFC3339, st.At)
	if err != nil {
		return time.Time{}
	}
	return at
}

// watchSpan 这一段从哪一刻起看（start：等过控制器的从它处理到的那一刻起重新盯）、观察期从哪起算
// （from：从滚动完成起盯的、已滚动完成时从那一刻，否则就是 start）
func watchSpan(plan *model.ActionPlan, w window) (start, from time.Time) {
	start = w.start
	if at := markerAt(plan, w, model.PlanCodeControllerCaughtUp); !at.IsZero() {
		start = at
	}
	if done := markerAt(plan, w, model.PlanCodeRolloutDone); plan.WatchFrom == model.WatchFromRolloutDone && !done.IsZero() {
		return start, done
	}
	return start, start
}

// freshSince 快照是不是在 at 之后取的：进入观察前取的快照还是改动之前的样子，不能据此认滚动完成（没有取的时刻时照常认）
func freshSince(snap *cluster.ClusterSnapshot, at time.Time) bool {
	return snap.FetchedAt.IsZero() || !snap.FetchedAt.Before(at)
}

// readServiceCriteria 期满时按判定窗口现查服务指标（每个服务一次）；查失败的为读不到（下一轮再查，期满后最多顺延 noDataGrace）
func (s *PlanService) readServiceCriteria(plan *model.ActionPlan, from, to time.Time) map[readingKey]Reading {
	out := map[readingKey]Reading{}
	if s.src.Services == nil {
		return out
	}
	ctx, cancel := context.WithTimeout(s.ctx, watchTick)
	defer cancel()
	stats := map[string]*apm.APMService{}
	for _, cr := range plan.Criteria {
		if !model.IsServiceCriterion(cr.Metric) {
			continue
		}
		ns, env := serviceOfCriterion(plan, cr)
		statsKey := cr.EntityKey + "|" + cr.Service
		st, seen := stats[statsKey]
		if !seen {
			var err error
			st, err = s.src.Services.ServiceStats(ctx, plan.ClusterID, ns, cr.Service, env, from, to)
			if err != nil {
				log.Warn("现查服务指标失败，下一轮再查", "plan", plan.ID, "service", cr.Service, "err", err)
				continue
			}
			stats[statsKey] = st
		}
		r := Reading{Known: true}
		if st != nil {
			r.Samples = st.SpanCount
			switch cr.Metric {
			case model.CriterionServiceP99:
				r.Value = st.P99Ms
			case model.CriterionServiceErrorRate:
				if st.SpanCount > 0 {
					r.Value = float64(st.ErrorCount) / float64(st.SpanCount)
				}
			}
		}
		out[readingKeyOf(cr)] = r
	}
	return out
}

// serviceOfCriterion 服务指标对的哪个服务：条件记着服务实体键时按它（服务的命名空间与环境）；
// 键里没有环境（没报环境、或环境进键之前建的方案）时环境不定（ServiceStats 只在一个环境有数据时取它）；
// 键认不出时按方案目标的命名空间（与以前一样）
func serviceOfCriterion(plan *model.ActionPlan, cr model.PlanCriterion) (namespace string, env *string) {
	if id, ok := aiops.ParseServiceKey(cr.EntityKey); ok && id.Name == cr.Service {
		if id.Env != "" {
			e := id.Env
			return id.Namespace, &e
		}
		return id.Namespace, nil
	}
	return plan.Change.Target.Namespace, nil
}
