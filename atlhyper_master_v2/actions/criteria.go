package actions

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// 观察期与判定的业务参数（后端定，随方案给出）
const (
	defaultWatch = 10 * time.Minute
)

// Reading 一个条件这一轮读到的数：Known = 读到了；Samples = 判定窗口里的请求数（服务指标用，其余为 -1）；
// Partial = 读到的只是一部分（滚动完成之后 Pod 重建过，之前的容器结束记录看不到）
type Reading struct {
	Value   float64
	Known   bool
	Samples int64
	Partial bool
}

// readingKey 一个读数是哪个对象的哪个指标：一个改动背后有几个服务时，同一个指标每个服务各有一份读数
type readingKey struct{ metric, entityKey, service string }

func readingKeyOf(c model.PlanCriterion) readingKey {
	return readingKey{metric: c.Metric, entityKey: c.EntityKey, service: c.Service}
}

// Outcome 一个条件（或整个方案）这一轮的结果
type Outcome int

const (
	OutcomePending Outcome = iota // 还没到期，也没有提前不达标
	OutcomeMet                    // 达标
	OutcomeNotMet                 // 没达标
	OutcomeNoData                 // 期满了还读不到
	OutcomePartial                // 期满了只看得到一部分（滚动完成之后 Pod 重建过，之前的容器结束记录看不到）
	OutcomeTooFew                 // 服务指标：判定窗口里请求太少，没法判
)

// earlyFail 这一项一旦不满足就不会再满足（只增不减）：观察期内随时可判没达标
var earlyFail = map[string]bool{model.CriterionRestarts: true, model.CriterionOOMKills: true}

// knownMetric 判得了的指标
var knownMetric = map[string]bool{
	model.CriterionAvailable: true, model.CriterionRestarts: true, model.CriterionOOMKills: true,
	model.CriterionServiceP99: true, model.CriterionServiceErrorRate: true,
}

// JudgeCriterion 判一个条件（纯函数）：只增不减的指标随时可判没达标，其余期满才判；
// 服务指标样本少于 MinSamples → 数据不够；读不到 → 期满前等、期满后没数据（期满后顺延多久由调用方定）
func JudgeCriterion(c model.PlanCriterion, r Reading, due bool) Outcome {
	if !knownMetric[c.Metric] {
		return OutcomeNotMet // 建方案时不会出现，这里兜底
	}
	if !r.Known {
		if due {
			return OutcomeNoData
		}
		return OutcomePending
	}
	if model.IsServiceCriterion(c.Metric) && r.Samples < c.MinSamples {
		if due {
			return OutcomeTooFew
		}
		return OutcomePending
	}
	met := compare(r.Value, c.Op, c.Value)
	if r.Partial && met {
		// 看得到的这部分达标不等于真的达标：期满前等、期满后看不全（看得到的已经没达标照常判）
		if due {
			return OutcomePartial
		}
		return OutcomePending
	}
	switch {
	case !met && earlyFail[c.Metric]:
		return OutcomeNotMet
	case !due:
		return OutcomePending
	case met:
		return OutcomeMet
	}
	return OutcomeNotMet
}

// combineOutcomes 方案整体：任一没达标 → 没达标；还有在等的 → 等；有读不到 → 没数据；有看不全 → 看不全；有请求太少 → 数据不够；全部达标 → 达标
func combineOutcomes(outcomes []Outcome) Outcome {
	has := map[Outcome]bool{}
	for _, o := range outcomes {
		has[o] = true
	}
	switch {
	case has[OutcomeNotMet]:
		return OutcomeNotMet
	case has[OutcomePending]:
		return OutcomePending
	case has[OutcomeNoData]:
		return OutcomeNoData
	case has[OutcomePartial]:
		return OutcomePartial
	case has[OutcomeTooFew]:
		return OutcomeTooFew
	}
	return OutcomeMet
}

// evaluate 一轮判断：工作负载指标从快照读（重启与内存超限从 countFrom 起数），服务指标用期满时现查的读数（没查时为读不到）。
// rolloutDone 滚动完成的时刻（还没完为零值）：之后才建的 Pod 是被删掉重建的，重启与内存超限看不全。
// 要用的数据这一轮没采到的条件按读不到算（见 criterionCollected）。对象不在快照里时 missing = true（调用方先用 judgeable 核过这一类采到了）。
// unmet 是已经有结论、但没算达标的条件（没达标、读不到、看不全、请求太少），还在等的不列
func evaluate(snap *cluster.ClusterSnapshot, c model.PlanChange, criteria []model.PlanCriterion, countFrom, rolloutDone time.Time, due bool, service map[readingKey]Reading) (outcome Outcome, unmet []model.PlanCriterionResult, missing bool) {
	w := findWorkload(snap, c.Target.Kind, c.Target.Namespace, c.Target.Name)
	if w == nil {
		return OutcomeNotMet, nil, true
	}
	outcomes := make([]Outcome, 0, len(criteria))
	for _, cr := range criteria {
		var r Reading
		switch {
		case model.IsServiceCriterion(cr.Metric):
			r = service[readingKeyOf(cr)] // 没现查（还没到期）时为读不到：期满前判「等」
		case !criterionCollected(snap, c.Target, cr.Metric):
			// 读不到：沿用的记录可能漏了新的终止，留空的会数成零
		default:
			if v, ok := measure(snap, w, c.Target, cr.Metric, countFrom); ok {
				r = Reading{Value: v, Known: true, Samples: -1, Partial: readsTerminations[cr.Metric] && rebuiltSince(snap, c.Target, rolloutDone)}
			}
		}
		o := JudgeCriterion(cr, r, due)
		outcomes = append(outcomes, o)
		if code, listed := unmetOutcome[o]; listed {
			unmet = append(unmet, unmetResult(cr, r, code))
		}
	}
	return combineOutcomes(outcomes), unmet, false
}

// unmetOutcome 有结论但没算达标的几种 → 记进步骤的写法
var unmetOutcome = map[Outcome]string{
	OutcomeNotMet: model.PlanUnmetNotMet, OutcomeNoData: model.PlanUnmetNoData,
	OutcomePartial: model.PlanUnmetPartial, OutcomeTooFew: model.PlanUnmetTooFew,
}

func unmetResult(cr model.PlanCriterion, r Reading, outcome string) model.PlanCriterionResult {
	out := model.PlanCriterionResult{Metric: cr.Metric, EntityKey: cr.EntityKey, Service: cr.Service, Op: cr.Op, Value: cr.Value, Outcome: outcome}
	if r.Known {
		out.Actual, out.Samples = &r.Value, max(r.Samples, 0)
	}
	return out
}

// rolledOut 滚动完了没有：可用副本全部满足（与 workload.available 同一个判断）
func rolledOut(snap *cluster.ClusterSnapshot, c model.PlanChange) bool {
	w := findWorkload(snap, c.Target.Kind, c.Target.Namespace, c.Target.Name)
	if w == nil {
		return false
	}
	v, ok := measure(snap, w, c.Target, model.CriterionAvailable, time.Time{})
	return ok && v >= 1
}

// readsTerminations 读容器上一次结束记录的条件：Pod 被删掉重建后之前的记录看不到
var readsTerminations = map[string]bool{model.CriterionRestarts: true, model.CriterionOOMKills: true}

// rebuiltSince 对象的 Pod 里有没有在 at（滚动完成）之后才建的；at 为零值（还没滚动完）时不算
func rebuiltSince(snap *cluster.ClusterSnapshot, t model.PlanTarget, at time.Time) bool {
	if at.IsZero() {
		return false
	}
	pods, _ := serviceresolve.Of(snap).PodsOwnedBy(t.Namespace, t.Kind, t.Name)
	for _, p := range pods {
		if p.Summary.CreatedAt.After(at) {
			return true
		}
	}
	return false
}

func measure(snap *cluster.ClusterSnapshot, w *workload, t model.PlanTarget, metric string, countFrom time.Time) (float64, bool) {
	switch metric {
	case model.CriterionAvailable:
		if w.want == 0 {
			return 1, true
		}
		// 滚动更新卡住（新 Pod 起不来）时旧 Pod 仍可用：要新模板的副本都起来、且没有起不来的，才算全部可用
		if w.unavailable > 0 {
			return float64(max(w.want-w.unavailable, 0)) / float64(w.want), true
		}
		return float64(min(w.available, w.updated)) / float64(w.want), true
	case model.CriterionRestarts:
		return float64(countTerminations(snap, t, countFrom, "")), true
	case model.CriterionOOMKills:
		return float64(countTerminations(snap, t, countFrom, oomKilledReason)), true
	}
	return 0, false
}

func compare(v float64, op string, target float64) bool {
	switch op {
	case "eq":
		return v == target
	case "lte":
		return v <= target
	case "gte":
		return v >= target
	}
	return false
}
