package core

import (
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/statemachine"
	"AtlHyper/atlhyper_master/detect/datagap/telemetrygap"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// evidenceKinds 状态机判断要看的 K8s 几类（采集器类别名）：Pod 的异常与归属、事件、Job 与定时任务、节点，判对象在不在用的 Service、Ingress
var evidenceKinds = []string{
	cluster.StaleKindPods, cluster.StaleKindReplicaSets, cluster.StaleKindEvents, cluster.StaleKindJobs, cluster.StaleKindCronJobs,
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
	// others 去掉看得到每分钟的数的那些信号（byMinute）之后各实体的风险：好没好、什么时候好的还要不要看它们（real_span.go）；
	// sharp 错误率、P99 过了固定的线的实体
	others map[string]float64
	sharp  map[string]bool
}

// roundEvidence 这一轮各路的采集情况（K8s 按快照的 StaleKinds；OTel 按 Agent 标的 StaleSignals，整份没带时以前带过的各路算没采到），
// 并把没有新证据的异常（同一批请求再读到的服务统计、没有新的慢请求的 P99、在好转的、来自采集断了的那一路）拿掉重算一遍风险；
// 有低流量服务的失败信号时，再把它们也拿掉算一遍（升级的依据，见 aiops.LowTrafficEvidence）。
// 判同一批请求、有没有新的慢请求、低流量都按信号读自的服务（AnomalyResult.ReadingKey）。rerank 不为 nil 时有服务信号从别的名字换到了实体上
// （routeServiceSignals，值是换过的全部服务信号）：重算时先按各自读自的服务拿掉，再在剩下的里取同一实体同一指标的最高分，
// 一条旧读数的高分不会盖住另一个名字的新失败
func (e *engine) roundEvidence(clusterID string, snap *cluster.ClusterSnapshot, telemetry telemetrygap.State, graph *aiops.DependencyGraph, results, rerank []*aiops.AnomalyResult) *roundEvidence {
	ev := &roundEvidence{gaps: sourceGaps(snap, e.otelSeen.observe(clusterID, snap, e.clockNow()), telemetry)}
	repeated, slowOld := repeatedServiceKeys(snap.OTel), slowNotNewKeys(snap.OTel)
	low := lowTrafficRows(snap.OTel)
	weak := func(a *aiops.AnomalyResult) bool { return aiops.IsLowTrafficFailure(a, low) }
	candidates := results
	if rerank != nil {
		candidates = append(slices.Clone(results), rerank...)
	}
	if len(low) > 0 && slices.ContainsFunc(candidates, weak) {
		ev.lowTraffic = make(map[string]bool)
		for _, a := range candidates {
			if weak(a) {
				ev.lowTraffic[a.EntityKey] = ev.lowTraffic[a.EntityKey] || low[a.ReadingKey()].NewErrors
			}
		}
	}
	rescore := func(drop func(*aiops.AnomalyResult) bool) map[string]float64 {
		current := results
		if rerank != nil {
			current = mergeAnomalyResults(slices.DeleteFunc(slices.Clone(results), drop), slices.DeleteFunc(slices.Clone(rerank), drop))
		}
		return e.scorer.FreshFinalRisks(clusterID, graph, current, func(a *aiops.AnomalyResult) bool { return !drop(a) })
	}
	if e.sustained != nil && slices.ContainsFunc(candidates, func(a *aiops.AnomalyResult) bool { return a.IsAnomaly && isServiceAnomaly(a) }) {
		ev.others, ev.sharp = rescore(func(a *aiops.AnomalyResult) bool { return byMinute(a.MetricName) }), map[string]bool{}
		for _, a := range candidates {
			if a.IsAnomaly && byMinute(a.MetricName) && (a.AbsoluteBreach || a.MetricName != aiops.MetricAPMErrorRate) {
				ev.sharp[a.EntityKey] = true
			}
		}
	}
	easing := e.easingAnomalies(clusterID, candidates)
	if len(repeated) == 0 && len(slowOld) == 0 && len(easing) == 0 && len(ev.gaps) == 0 && ev.lowTraffic == nil {
		return ev
	}
	notNew := func(a *aiops.AnomalyResult) bool {
		if !a.IsAnomaly {
			return false
		}
		if easing[a] {
			return true
		}
		source := aiops.SourceOfMetric(a.MetricName)
		if _, gap := ev.gaps[source]; gap && source != "" {
			return true
		}
		if aiops.IsServiceLatencyMetric(a.MetricName) && slowOld[a.ReadingKey()] {
			return true
		}
		return source == aiops.SourceAPMServices && repeated[a.ReadingKey()]
	}
	if slices.ContainsFunc(candidates, notNew) {
		ev.fresh = rescore(notNew)
	}
	if ev.lowTraffic != nil {
		ev.other = rescore(func(a *aiops.AnomalyResult) bool { return notNew(a) || weak(a) })
	}
	return ev
}

// isServiceAnomaly 这条异常落在一个服务上
func isServiceAnomaly(a *aiops.AnomalyResult) bool {
	return aiops.ExtractEntityType(a.EntityKey) == "service"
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

// sourceGaps 这一轮采集断了的几路。otelLast 是以前最近一次带了 OTel 的时刻（零值 = 从没带过：没接 OTel，不算断）；
// telemetry 判成断着时（采集器停了：查得到、没有新数据），OTel 各路都算没采到 —— 统计窗口走空与真的好了从数值上分不出来
func sourceGaps(snap *cluster.ClusterSnapshot, otelLast time.Time, telemetry telemetrygap.State) map[aiops.EvidenceSource]aiops.EvidenceGap {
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
	if snap.OTel != nil && telemetry.Broken {
		for _, source := range aiops.OTelSources {
			gaps[source] = aiops.EvidenceGap{Source: source, State: aiops.EvidenceNotCollected, LastSuccessAt: timeOrNil(telemetry.LastDataAt)}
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
		lowBySubject[key].Signals++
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
