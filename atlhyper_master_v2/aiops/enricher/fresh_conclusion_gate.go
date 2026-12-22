// atlhyper_master_v2/aiops/enricher/fresh_conclusion_gate.go
// 上一份结论还新、之后没有新的证据：自动深度分析不再做一遍，时间线写明沿用哪一份、依据是什么。
// 一切自动的深度分析（开立、升级、严重度升档、先等一小段到点的、复发后的）都过 maybeTriggerAnalysisReq，这条与去重、复发限次、
// 很快自己恢复在那里按先后判；间隔沿用复发重查的那一个（model.AutoReinvestigateAfterSeconds）。人点的不经这里，
// 组员加入后的重查（TriggerAutoRegroup）就是因为有了新的受影响对象，也不受它限制。摘要照常
package enricher

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/incident"
	"AtlHyper/atlhyper_master_v2/aiops/severity"
	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// ChangesReader 变更时间线（与变更页同一份，service/query 满足）
type ChangesReader interface {
	ListChanges(ctx context.Context, q model.ChangeListQuery) (*model.ChangeListResponse, error)
}

// SetChanges 接上变更记录：判断上一份结论之后有没有新的变更（不接时说不清有没有，一律照常查）
func (e *Enricher) SetChanges(r ChangesReader) { e.changes = r }

// freshChangeKinds 哪些变更算「新的证据」：照常跑的定时任务与 Job、AtlHyper 自己的设置不算
var freshChangeKinds = []string{changes.KindRollout, changes.KindScale, changes.KindConfigChanged, changes.KindNodeCordoned, changes.KindNodeUncordoned,
	changes.KindNodeRebooted, changes.KindNodeNICDown, changes.KindCommand, changes.KindPlanExecuted, changes.KindPlanRolledBack, changes.KindPodImageChanged}

// maxFreshChanges 一次最多看几条变更：只要其中有一条相干的就照常查
const maxFreshChanges = 200

// conclusionState 判断上一份结论还能不能沿用要的事实（变更另查）
type conclusionState struct {
	report       *database.AIReport // 这起事件最近一份深度分析（谁发起的都算）；没有为 nil
	roundStart   time.Time          // 这一轮的起点
	segmentStart time.Time          // 最后一段的开始（没复发过 = 事件的开始）
	severity     string             // 现在的严重度
	members      int
	signals      []*database.AIOpsIncidentSignal
	impacts      []*database.AIOpsIncidentImpact
}

// since 从什么时候起的证据上一份结论没看到：开始查的那一刻
func (s conclusionState) since() time.Time {
	return s.report.CreatedAt.Add(-time.Duration(s.report.DurationMs) * time.Millisecond)
}

// confidence 上一份结构化结论的把握；不是结构化的、没有证实了的判断或把握不高（与方案自动执行同一个门槛）时 ok = false
func (s conclusionState) confidence() (float64, bool) {
	if s.report == nil || s.report.Findings == "" {
		return 0, false
	}
	var f model.InvestigationFindings
	if err := json.Unmarshal([]byte(s.report.Findings), &f); err != nil {
		return 0, false
	}
	return f.Confidence, f.WellFounded()
}

// stillHolds 上一份结论还能沿用：把握高、在这一轮里、不超过自动重查的间隔，之后没有新的信号种类、新的受影响对象。
// 严重度升高本身不是新证据；但报告之后又复发、严重度更高的照旧重查（与复发限次同一条规则，见 recurrenceSkip）
func (s conclusionState) stillHolds(now time.Time) bool {
	if _, ok := s.confidence(); !ok {
		return false
	}
	since := s.since()
	if since.Before(s.roundStart) || now.Sub(s.report.CreatedAt) >= time.Duration(model.AutoReinvestigateAfterSeconds)*time.Second {
		return false
	}
	raised := s.report.IncidentSeverity != "" && severity.Rank(s.severity) > severity.Rank(s.report.IncidentSeverity)
	if raised && s.segmentStart.After(since) {
		return false
	}
	if s.report.IncidentMembers > 0 && s.members > s.report.IncidentMembers {
		return false
	}
	return !newSignals(s.signals, since) && !slices.ContainsFunc(s.impacts, func(i *database.AIOpsIncidentImpact) bool { return i.FirstSeen.After(since) })
}

// newSignals since 之后有没有出现过新的信号种类，或信号出在新的对象上
func newSignals(signals []*database.AIOpsIncidentSignal, since time.Time) bool {
	kinds, entities := map[string]bool{}, map[string]bool{}
	for _, s := range signals {
		if !s.FirstSeen.After(since) {
			kinds[incident.SignalOf(s.Metric)], entities[s.EntityKey] = true, true
		}
	}
	return slices.ContainsFunc(signals, func(s *database.AIOpsIncidentSignal) bool {
		return !kinds[incident.SignalOf(s.Metric)] || !entities[s.EntityKey]
	})
}

// reuseConclusion 这次自动深度分析沿用上一份结论、不再做：时间线记一条（同一起、同一种触发只记一条）并在日志里写上一份用了多少 token。
// 读不到（库、变更）时说不清有没有新证据，照常查
func (bt *backgroundTrigger) reuseConclusion(evt triggerEvent, trigger string) bool {
	if trigger == TriggerAutoRegroup {
		return false
	}
	ctx, cancel := context.WithTimeout(bt.lifetime(), 10*time.Second)
	defer cancel()
	now := bt.clockNow()
	s, inc, err := bt.enricher.conclusionStateOf(ctx, evt)
	if err != nil {
		log.Warn("读上一份结论失败，自动深度分析照常做", "incident", evt.IncidentID, "err", err)
		return false
	}
	if !s.stillHolds(now) {
		return false
	}
	changed, err := bt.enricher.changedSince(ctx, inc, s, now)
	if err != nil {
		log.Warn("读上一份结论之后的变更失败，自动深度分析照常做", "incident", evt.IncidentID, "err", err)
		return false
	}
	if changed {
		return false
	}
	confidence, _ := s.confidence()
	tokens := s.report.InputTokens + s.report.OutputTokens
	log.Info("沿用上一份结论，不再自动做深度分析", "incident", evt.IncidentID, "trigger", evt.Trigger, "report", s.report.ID, "lastTokens", tokens)
	if bt.noteSkipOnce(evt.IncidentID, aiops.InvestigationSkipFreshConclusion+"/"+evt.Trigger, now) {
		bt.enricher.recordSkip(ctx, evt.IncidentID, now, aiops.InvestigationSkip{Reason: aiops.InvestigationSkipFreshConclusion, Trigger: evt.Trigger,
			LastAt: s.report.CreatedAt.UTC(), ConfidencePct: int(math.Round(confidence * 100)), LastTokens: tokens})
	}
	return true
}

// conclusionStateOf 从库里读这起事件最近一份深度分析与现在的样子
func (e *Enricher) conclusionStateOf(ctx context.Context, evt triggerEvent) (conclusionState, *database.AIOpsIncident, error) {
	s := conclusionState{severity: evt.Severity}
	if e.reportRepo == nil || e.changes == nil {
		return s, nil, nil
	}
	reports, err := e.reportRepo.ListByIncident(ctx, evt.IncidentID)
	if err != nil {
		return s, nil, fmt.Errorf("读调查报告: %w", err)
	}
	for _, r := range reports {
		if r.Role == aiops.InvestigationRoleAnalysis && (s.report == nil || r.CreatedAt.After(s.report.CreatedAt)) {
			s.report = r
		}
	}
	if s.report == nil {
		return s, nil, nil
	}
	inc, err := e.incidentRepo.GetByID(ctx, evt.IncidentID)
	if err != nil || inc == nil {
		return conclusionState{}, nil, fmt.Errorf("读事件: %w", err)
	}
	timeline, err := e.incidentRepo.GetTimeline(ctx, inc.ID)
	if err != nil {
		return conclusionState{}, nil, fmt.Errorf("读时间线: %w", err)
	}
	segments := segmentsOf(inc, timeline)
	s.roundStart, s.segmentStart = segments[incident.RoundStart(segments)].StartedAt, segments[len(segments)-1].StartedAt
	entities, err := e.incidentRepo.GetEntities(ctx, inc.ID)
	if err != nil {
		return conclusionState{}, nil, fmt.Errorf("读成员: %w", err)
	}
	s.members = len(entities)
	if s.signals, err = e.incidentRepo.GetSignals(ctx, inc.ID); err != nil {
		return conclusionState{}, nil, fmt.Errorf("读信号: %w", err)
	}
	if s.impacts, err = e.incidentRepo.ListImpacts(ctx, inc.ID); err != nil {
		return conclusionState{}, nil, fmt.Errorf("读被连带的对象: %w", err)
	}
	return s, inc, nil
}

// changedSince 上一份结论开始查之后有没有相干的变更：主体、出过信号的对象、被连带的对象所在的命名空间里的，或节点上的。
// 这起事件一个命名空间也认不出（如对外域名）时，集群里的都算
func (e *Enricher) changedSince(ctx context.Context, inc *database.AIOpsIncident, s conclusionState, now time.Time) (bool, error) {
	out, err := e.changes.ListChanges(ctx, model.ChangeListQuery{ClusterID: inc.ClusterID, From: s.since().UTC(), To: now.UTC(), Kinds: freshChangeKinds, Limit: maxFreshChanges})
	if err != nil {
		return false, err
	}
	namespaces := map[string]bool{}
	add := func(key string) {
		if ns, _, _ := aiops.SplitEntityKey(key); ns != "" {
			namespaces[ns] = true
		}
	}
	add(inc.Subject)
	for _, sig := range s.signals {
		add(sig.EntityKey)
	}
	for _, i := range s.impacts {
		add(i.EntityKey)
	}
	return slices.ContainsFunc(out.Items, func(it model.ChangeItem) bool {
		ns, _, _ := aiops.SplitEntityKey(it.Entity.Key)
		return ns == "" || len(namespaces) == 0 || namespaces[ns]
	}), nil
}
