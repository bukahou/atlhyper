package core

import (
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/statemachine"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// evidenceKinds 状态机判断要看的 K8s 几类（采集器类别名）：Pod 的异常与归属、事件、Job、节点，判对象在不在用的 Service、Ingress
var evidenceKinds = []string{
	cluster.StaleKindPods, cluster.StaleKindReplicaSets, cluster.StaleKindEvents, cluster.StaleKindJobs,
	cluster.StaleKindNodes, cluster.StaleKindServices, cluster.StaleKindIngresses,
}

// roundEvidence 这一轮各路的采集情况，与只按新证据算的实体风险
type roundEvidence struct {
	gaps  map[aiops.EvidenceSource]aiops.EvidenceGap // 采集断了的几路
	fresh map[string]float64                         // 只按新证据算的各实体风险；nil = 与全部风险相同
	// lowTraffic 这一轮有低流量服务失败信号的实体（值 = 这一轮有没有新的失败）；other 是去掉这些信号、只按新证据算的各实体风险。
	// 没有这类信号时都为 nil
	lowTraffic map[string]bool
	other      map[string]float64
}

// roundEvidence 这一轮各路的采集情况（K8s 按快照的 StaleKinds；OTel 按 Agent 标的 StaleSignals，整份没带时以前带过的各路算没采到），
// 并把没有新证据的异常（同一批请求再读到的服务统计、来自采集断了的那一路）拿掉重算一遍风险；
// 有低流量服务的失败信号时，再把它们也拿掉算一遍（升级的依据，见 aiops.LowTrafficEvidence）
func (e *engine) roundEvidence(clusterID string, snap *cluster.ClusterSnapshot, graph *aiops.DependencyGraph, results []*aiops.AnomalyResult) *roundEvidence {
	ev := &roundEvidence{gaps: sourceGaps(snap, e.otelSeen.observe(clusterID, snap, e.clockNow()))}
	repeated := repeatedServiceKeys(snap.OTel)
	low := lowTrafficRows(snap.OTel)
	weak := func(a *aiops.AnomalyResult) bool { return aiops.IsLowTrafficFailure(a, low) }
	if len(low) > 0 && slices.ContainsFunc(results, weak) {
		ev.lowTraffic = make(map[string]bool)
		for _, a := range results {
			if weak(a) {
				ev.lowTraffic[a.EntityKey] = low[a.EntityKey].NewErrors
			}
		}
	}
	if len(repeated) == 0 && len(ev.gaps) == 0 && ev.lowTraffic == nil {
		return ev
	}
	notNew := func(a *aiops.AnomalyResult) bool {
		if !a.IsAnomaly {
			return false
		}
		source := aiops.SourceOfMetric(a.MetricName)
		if _, gap := ev.gaps[source]; gap && source != "" {
			return true
		}
		return source == aiops.SourceAPMServices && repeated[a.EntityKey]
	}
	if slices.ContainsFunc(results, notNew) {
		ev.fresh = e.scorer.FreshFinalRisks(clusterID, graph, results, func(a *aiops.AnomalyResult) bool { return !notNew(a) })
	}
	if ev.lowTraffic != nil {
		ev.other = e.scorer.FreshFinalRisks(clusterID, graph, results, func(a *aiops.AnomalyResult) bool { return !notNew(a) && !weak(a) })
	}
	return ev
}

// lowTrafficRows 这一轮低流量的服务（aiops.IsLowTrafficService），按服务实体键
func lowTrafficRows(otel *cluster.OTelSnapshot) map[string]apm.APMService {
	if otel == nil {
		return nil
	}
	var rows map[string]apm.APMService
	for _, row := range otel.APMServices {
		if !aiops.IsLowTrafficService(row) {
			continue
		}
		if rows == nil {
			rows = make(map[string]apm.APMService)
		}
		rows[aiops.ServiceKey(row.Namespace, row.Name, row.Environment)] = row
	}
	return rows
}

// sourceGaps 这一轮采集断了的几路。otelLast 是以前最近一次带了 OTel 的时刻（零值 = 从没带过：没接 OTel，不算断）
func sourceGaps(snap *cluster.ClusterSnapshot, otelLast time.Time) map[aiops.EvidenceSource]aiops.EvidenceGap {
	gaps := map[aiops.EvidenceSource]aiops.EvidenceGap{}
	for _, kind := range evidenceKinds {
		c := snap.CollectionOf(kind, snap.FetchedAt) // 刚收下的快照：不按整份太旧判
		if c.State != cluster.CollectionCollected {
			gaps[aiops.EvidenceSource(kind)] = aiops.EvidenceGap{Source: aiops.EvidenceSource(kind), State: aiops.EvidenceState(c.State), LastSuccessAt: timeOrNil(c.LastSuccessAt)}
		}
	}
	if snap.OTel == nil && !otelLast.IsZero() {
		for _, source := range aiops.OTelSources {
			gaps[source] = aiops.EvidenceGap{Source: source, State: aiops.EvidenceNotCollected, LastSuccessAt: timeOrNil(otelLast)}
		}
	}
	if snap.OTel != nil {
		// Agent 标出的这一轮查询失败的几路：沿用上一份的当沿用，没有可沿用的当没采到（旧版 Agent 不带：都按采到）
		for _, k := range snap.OTel.StaleSignals {
			source := aiops.EvidenceSource(k.Kind)
			if !slices.Contains(aiops.OTelSources, source) {
				continue
			}
			state := aiops.EvidenceReused
			if k.Unavailable {
				state = aiops.EvidenceNotCollected
			}
			gaps[source] = aiops.EvidenceGap{Source: source, State: state, LastSuccessAt: timeOrNil(k.LastSuccessAt)}
		}
	}
	return gaps
}

func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// attach 给各主体挂上判断依据：只按新证据算的风险（主体取成员里最高的，与 AggregateBySubject 同一口径），
// 与它所依据、这一轮采集断了的几路。证据全部是新的主体不挂
func (ev *roundEvidence) attach(subjectRisks map[string]*aiops.SubjectRisk, subjects map[string]string) {
	if ev == nil || (ev.fresh == nil && len(ev.gaps) == 0 && ev.lowTraffic == nil) {
		return
	}
	subjectOf := func(entityKey string) string {
		if subjectKey, ok := subjects[entityKey]; ok {
			return subjectKey
		}
		return entityKey
	}
	bySubject := maxBySubject(ev.fresh, subjectOf)
	otherBySubject := maxBySubject(ev.other, subjectOf)
	var lowBySubject map[string]*aiops.LowTrafficEvidence
	for entityKey, newFailure := range ev.lowTraffic {
		if lowBySubject == nil {
			lowBySubject = make(map[string]*aiops.LowTrafficEvidence)
		}
		key := subjectOf(entityKey)
		if lowBySubject[key] == nil {
			lowBySubject[key] = &aiops.LowTrafficEvidence{}
		}
		lowBySubject[key].NewFailure = lowBySubject[key].NewFailure || newFailure
	}
	for key, sr := range subjectRisks {
		if sr == nil {
			continue
		}
		var gaps []aiops.EvidenceGap
		for _, source := range aiops.SubjectSources(key) {
			if g, ok := ev.gaps[source]; ok {
				gaps = append(gaps, g)
			}
		}
		low := lowBySubject[key]
		if bySubject == nil && len(gaps) == 0 && low == nil {
			continue
		}
		fresh := sr.RFinal
		if bySubject != nil {
			fresh = min(bySubject[key], sr.RFinal)
		}
		if low != nil {
			low.OtherRFinal = min(otherBySubject[key], fresh)
		}
		sr.Evidence = &aiops.SubjectEvidence{FreshRFinal: fresh, Gaps: gaps, LowTraffic: low}
	}
}

// maxBySubject 各实体的风险按主体取成员里最高的（与 AggregateBySubject 同一口径）；entityRisks 为 nil 时 nil
func maxBySubject(entityRisks map[string]float64, subjectOf func(string) string) map[string]float64 {
	if entityRisks == nil {
		return nil
	}
	out := make(map[string]float64, len(entityRisks))
	for entityKey, r := range entityRisks {
		key := subjectOf(entityKey)
		out[key] = max(out[key], r)
	}
	return out
}

// absenceCheck 这一轮不在评估里的主体能不能按对象已删除判：判它在不在的那几路有一路断了就不能（nil = 都能）
func (ev *roundEvidence) absenceCheck() statemachine.AbsenceCheck {
	if ev == nil || len(ev.gaps) == 0 {
		return nil
	}
	return func(subjectKey string) *aiops.EvidenceGap {
		for _, source := range aiops.SubjectPresenceSources(subjectKey) {
			if g, ok := ev.gaps[source]; ok {
				return &g
			}
		}
		return nil
	}
}

// otelPresence 各集群最近一次带了 OTel 的快照时刻（只在内存里：主控重启后从「没带过」起算）
type otelPresence struct {
	mu     sync.Mutex
	lastAt map[string]time.Time
}

// observe 记下这一份快照带没带 OTel，返回在它之前最近一次带了 OTel 的时刻（从没带过为零值）。
// 时刻取快照的采集时刻，没有时取 now
func (p *otelPresence) observe(clusterID string, snap *cluster.ClusterSnapshot, now time.Time) time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	last := p.lastAt[clusterID]
	if snap.OTel != nil {
		at := snap.FetchedAt
		if at.IsZero() {
			at = now
		}
		if p.lastAt == nil {
			p.lastAt = make(map[string]time.Time)
		}
		p.lastAt[clusterID] = at
	}
	return last
}
