package enricher

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// reportsByIncident 各起事件各自的调查记录
type reportsByIncident struct {
	captureReportRepo
	runs map[string][]*database.AIReport
}

func (r *reportsByIncident) ListByIncident(_ context.Context, id string) ([]*database.AIReport, error) {
	return r.runs[id], nil
}

func autoReport(id, trigger string, at time.Time) *database.AIReport {
	return &database.AIReport{IncidentID: id, Role: "background", Trigger: trigger, IncidentSeverity: "high", IncidentMembers: 1, CreatedAt: at}
}

// 新开的一起：同一个对象、同一条检测 24 小时内（跨事件算）已自动调查够次数，跳过并记在新事件的时间线（写明按对象算）；
// 别的检测开的、超过 24 小时的不算
func TestBackgroundTrigger_SubjectDailyCapAcrossIncidents(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	same := func(id string) *database.AIOpsIncident {
		return &database.AIOpsIncident{ID: id, ClusterID: "cluster-1", State: "stable", Severity: "high", Subject: "shop/ingress/web",
			Source: database.IncidentSourceDetector, DetectorKey: string(model.DetectorProbeUnreachable), DetectorTarget: "web.example.com", StartedAt: now.Add(-20 * time.Hour)}
	}
	inc := same("inc-new")
	inc.State, inc.StartedAt, inc.PreviousIncidentID = "incident", now.Add(-time.Minute), "inc-b"
	other := same("inc-c")
	other.Source, other.DetectorKey, other.DetectorTarget, other.ConditionID = database.IncidentSourceCondition, "", "", "cond-1"
	repo := &timelineRepo{mockIncidentRepo: mockIncidentRepo{incident: inc, entities: makeTestEntities(), timeline: makeTestTimeline(),
		byEntity: []*database.AIOpsIncident{inc, same("inc-a"), same("inc-b"), other}}}
	lastAt := now.Add(-2 * time.Hour)
	reports := &reportsByIncident{runs: map[string][]*database.AIReport{
		"inc-a": {autoReport("inc-a", TriggerIncidentCreated, now.Add(-20*time.Hour))},
		"inc-b": {autoReport("inc-b", TriggerIncidentCreated, now.Add(-3*time.Hour)), autoReport("inc-b", TriggerStateEscalated, lastAt)},
		"inc-c": {autoReport("inc-c", TriggerIncidentCreated, now.Add(-time.Hour)), autoReport("inc-c", TriggerIncidentCreated, now.Add(-30*time.Minute))},
	}}
	svc := newMockAIService(`{"summary":"s","rootCauseAnalysis":"r","recommendations":[]}`)
	bt := &backgroundTrigger{enricher: NewEnricher(repo, reports, svc), seen: map[autoDedupKey]time.Time{}}

	bt.processSync(triggerEvent{IncidentID: inc.ID, Severity: "high", Trigger: TriggerIncidentCreated})
	if svc.callCount.Load() != 0 {
		t.Fatalf("同一对象同一条检测 24 小时内已 3 次：不应再调模型（调了 %d 次）", svc.callCount.Load())
	}
	if len(repo.added) != 1 || repo.added[0].EventType != aiops.TimelineInvestigationSkipped || repo.added[0].IncidentID != inc.ID {
		t.Fatalf("新事件的时间线记一条：%+v", repo.added)
	}
	var d aiops.InvestigationSkip
	if err := json.Unmarshal([]byte(repo.added[0].Detail), &d); err != nil || d.Reason != aiops.InvestigationSkipDailyCap || d.Scope != aiops.InvestigationScopeSubject ||
		d.Runs != 3 || !d.LastAt.Equal(lastAt) || d.PerDay != model.AutoInvestigationsPerDay {
		t.Errorf("按对象算的每天上限：%+v %v", d, err)
	}

	// 最早那次滑出 24 小时：照常查
	reports.runs["inc-a"][0].CreatedAt = now.Add(-25 * time.Hour)
	bt.seen = map[autoDedupKey]time.Time{}
	bt.processSync(triggerEvent{IncidentID: inc.ID, Severity: "high", Trigger: TriggerIncidentCreated})
	if svc.callCount.Load() != 1 || len(repo.added) != 1 {
		t.Errorf("24 小时内只有 2 次：照常查（调了 %d 次、时间线 %d 条）", svc.callCount.Load(), len(repo.added))
	}
}

// 给模型的时间线：按对象算的那一条写明是跨事件算的
func TestTimelineText_SubjectCap(t *testing.T) {
	raw, _ := json.Marshal(aiops.InvestigationSkip{Reason: aiops.InvestigationSkipDailyCap, Scope: aiops.InvestigationScopeSubject, Runs: 3, PerDay: 3})
	got := timelineText(&database.AIOpsIncidentTimeline{EventType: aiops.TimelineInvestigationSkipped, Detail: string(raw)})
	if got != "新开的这一起没有自动调查：同一对象、同一条检测 24 小时内已自动调查 3 次（跨事件算）" {
		t.Errorf("%q", got)
	}
}

// 风险状态机开的事件（来源 detected，没有条件与自带检测）另开一起时：「同一条检测」= 同一主体、同一来源，跨事件照样限次数
func TestBackgroundTrigger_SubjectDailyCapForDetectedIncidents(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	detected := func(id string) *database.AIOpsIncident {
		return &database.AIOpsIncident{ID: id, ClusterID: "cluster-1", State: "stable", Severity: "high", Subject: "shop/deployment/api",
			Source: database.IncidentSourceDetected, StartedAt: now.Add(-10 * time.Hour)}
	}
	inc := detected("inc-new")
	inc.State, inc.StartedAt, inc.PreviousIncidentID = "warning", now.Add(-time.Minute), "inc-b"
	repo := &timelineRepo{mockIncidentRepo: mockIncidentRepo{incident: inc, entities: makeTestEntities(), timeline: makeTestTimeline(),
		byEntity: []*database.AIOpsIncident{inc, detected("inc-a"), detected("inc-b")}}}
	reports := &reportsByIncident{runs: map[string][]*database.AIReport{
		"inc-a": {autoReport("inc-a", TriggerIncidentCreated, now.Add(-9*time.Hour)), autoReport("inc-a", TriggerStateEscalated, now.Add(-8*time.Hour))},
		"inc-b": {autoReport("inc-b", TriggerIncidentCreated, now.Add(-3*time.Hour))},
	}}
	svc := newMockAIService(`{"summary":"s","rootCauseAnalysis":"r","recommendations":[]}`)
	bt := &backgroundTrigger{enricher: NewEnricher(repo, reports, svc), seen: map[autoDedupKey]time.Time{}}

	bt.processSync(triggerEvent{IncidentID: inc.ID, Severity: "high", Trigger: TriggerIncidentCreated})
	if svc.callCount.Load() != 0 || len(repo.added) != 1 || repo.added[0].EventType != aiops.TimelineInvestigationSkipped {
		t.Errorf("同一主体的状态机事件 24 小时内已 3 次：跳过并记时间线（调了 %d 次、时间线 %+v）", svc.callCount.Load(), repo.added)
	}
}
