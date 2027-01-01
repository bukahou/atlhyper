// real_span.go 服务真的从哪一分钟坏起、哪一分钟好了：判成了异常的按每一分钟的数看着（sustained/watch.go），
// 已经好了的不再当异常，起止交给状态机（事件的开始、结束与清除保持期都按它）
package core

import (
	"sync"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/atlhyper_master/detect/aiops/sustained"
	"AtlHyper/atlhyper_master/intake/clockdiff"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// byMinute 这条异常看得到每分钟的数：服务的错误率、P99 过线
func byMinute(metric string) bool {
	return aiops.IsServiceErrorMetric(metric) || metric == aiops.MetricAPMHighP99Latency
}

// dropOver 服务的错误率、P99 判成异常的，按每分钟的数已经肯定好了的不算：窗口里剩下的是前面坏的那一段；
// 还坏着的，说出来的错误率从坏的那一刻起算（sustained.FailingShare）
func (e *engine) dropOver(clusterID string, results []*aiops.AnomalyResult) []*aiops.AnomalyResult {
	if e.sustained == nil {
		return results
	}
	now := e.clockNow()
	for i, r := range results {
		if !r.IsAnomaly || !byMinute(r.MetricName) {
			continue
		}
		e.sustained.Flagged(clusterID, r.ReadingKey(), r.MetricName, r.CurrentValue, now)
		if look, ok := e.sustained.LookAt(clusterID, r.ReadingKey(), r.MetricName); ok && look.Settled {
			quiet := *r // 复制：结果对象可能还被基线状态引用
			quiet.IsAnomaly, quiet.AbsoluteBreach, quiet.Score = false, false, 0
			results[i] = &quiet
			continue
		}
		if aiops.IsServiceErrorMetric(r.MetricName) {
			if share, ok := e.sustained.FailingShare(clusterID, r.ReadingKey(), now); ok {
				shown := *r // 只换说出来的数：分数、过没过线是按原来的数定的
				shown.CurrentValue = share
				if shown.Detail != "" {
					shown.Detail = baseline.ErrorRateDetail(share)
				}
				results[i] = &shown
			}
		}
	}
	return results
}

// objectSpanWithin 就绪条件早在这之前就变了的，不当成这一起的开始：那时候没当它是问题（一直起不来的旧副本之类）
const objectSpanWithin = 15 * time.Minute

// realSpans 各服务主体真的坏着的起止
type realSpans struct {
	mu sync.Mutex
	// others 集群 → 主体 → 最近一次还有别的信号（看不到每分钟的数的）撑着它的时刻
	others map[string]map[string]time.Time
}

// attachObjectSpans 给工作负载、Pod、节点挂上 K8s 自己记的时刻：没就绪的从就绪条件变成 False 起，都就绪了的到最后一个变成就绪为止
func attachObjectSpans(snap *cluster.ClusterSnapshot, subjectRisks map[string]*aiops.SubjectRisk, now time.Time) {
	shift := clockdiff.Shift(snap.FetchedAt, now)
	for key, sr := range subjectRisks {
		if sr == nil {
			continue
		}
		from, to, ok := aiops.ObjectSpan(key, snap)
		if !ok {
			continue
		}
		real := &aiops.RealSpan{}
		if !from.IsZero() && now.Sub(from.Add(shift)) <= objectSpanWithin {
			real.From = from.Add(shift)
		}
		if !to.IsZero() {
			real.To = to.Add(shift)
		}
		sr.Real = real
	}
}

// attachRealSpans 给服务主体挂上真的坏着的起止
func (e *engine) attachRealSpans(clusterID string, subjectRisks map[string]*aiops.SubjectRisk, subjects map[string]string, ev *roundEvidence, worse []sustained.Finding) {
	if e.sustained == nil || ev == nil {
		return
	}
	now := e.clockNow()
	left := maxBySubject(ev.others, func(key string) string {
		if s, ok := subjects[key]; ok {
			return s
		}
		return key
	})
	e.spans.mu.Lock()
	defer e.spans.mu.Unlock()
	if e.spans.others == nil {
		e.spans.others = map[string]map[string]time.Time{}
	}
	had, next := e.spans.others[clusterID], map[string]time.Time{}
	entities := map[string][]string{}
	for entity, subject := range subjects {
		entities[subject] = append(entities[subject], entity)
	}
	for key, sr := range subjectRisks {
		if sr == nil || aiops.ExtractEntityType(key) != "service" {
			continue
		}
		look, ok := e.sustained.BadSpan(clusterID, key)
		for _, entity := range entities[key] { // 事件照旧在旧的服务键上走的（service_key_change.go）
			if one, found := e.sustained.BadSpan(clusterID, entity); found && !ok {
				look, ok = one, true
			}
		}
		if !ok {
			continue
		}
		still, sharp, steady := left[key], ev.sharp[key], false
		for _, f := range worse {
			switch {
			case f.Entity != key:
			case !f.ByMinute:
				still = max(still, f.Risk)
			case f.Many:
				sharp = true
			default:
				steady = steady || !f.Held
			}
		}
		if still >= aiops.RiskCleared {
			next[key] = now
		} else if at, seen := had[key]; seen {
			next[key] = at
		}
		sr.Real = &aiops.RealSpan{ByMinute: true, From: look.From, Sharp: sharp && look.Going, Steady: steady && look.Going}
		if !look.Going {
			sr.Real.To = look.To
			if at := next[key]; at.After(sr.Real.To) {
				sr.Real.To = at
			}
		}
	}
	e.spans.others[clusterID] = next
}
