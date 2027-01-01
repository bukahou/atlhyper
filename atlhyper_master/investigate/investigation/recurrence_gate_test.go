package investigation

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 复发时要不要重新自动调查：距上次不到间隔、24 小时内次数够了都跳过；严重度升高、成员变多照常；
// 旧报告不知道当时的样子（空串 / 0），不算升高或变多
func TestRecurrenceSkip(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	after := time.Duration(model.AutoReinvestigateAfterSeconds) * time.Second
	run := func(ago time.Duration, sev string, members int) autoRun {
		return autoRun{at: now.Add(-ago), severity: sev, members: members}
	}
	cases := []struct {
		name    string
		runs    []autoRun
		sev     string
		members int
		want    string
	}{
		{"没自动调查过", nil, "high", 2, ""},
		{"刚查过、没有变化", []autoRun{run(time.Hour, "high", 2)}, "high", 2, aiops.InvestigationSkipInterval},
		{"刚查过、严重度升高", []autoRun{run(time.Hour, "high", 2)}, "critical", 2, ""},
		{"刚查过、成员变多", []autoRun{run(time.Hour, "high", 2)}, "high", 3, ""},
		{"刚查过、严重度降了（峰值不会降，按没变化算）", []autoRun{run(time.Hour, "high", 2)}, "medium", 2, aiops.InvestigationSkipInterval},
		{"刚查过、旧报告不知道当时的样子", []autoRun{run(time.Hour, "", 0)}, "critical", 5, aiops.InvestigationSkipInterval},
		{"过了间隔", []autoRun{run(after+time.Minute, "high", 2)}, "high", 2, ""},
		{"过了间隔、但 24 小时内已够次数", []autoRun{run(after+time.Minute, "high", 2), run(after+2*time.Hour, "high", 2), run(after+3*time.Hour, "high", 2)},
			"high", 2, aiops.InvestigationSkipDailyCap},
		{"够次数的有一次在 24 小时外", []autoRun{run(after+time.Minute, "high", 2), run(after+2*time.Hour, "high", 2), run(25*time.Hour, "high", 2)},
			"high", 2, ""},
	}
	for _, c := range cases {
		got, last := recurrenceSkip(now, c.runs, c.sev, c.members)
		if got != c.want {
			t.Errorf("%s：%q，期望 %q", c.name, got, c.want)
		}
		if got != "" && !last.at.Equal(c.runs[0].at) {
			t.Errorf("%s：上次应是最近的一次 %v", c.name, last.at)
		}
	}
}

// 库里的自动调查：只认自动触发的后台分析（一次自动调查算一次）；手动的、深度分析不另算
func TestAutoRunsOf(t *testing.T) {
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	runs := autoRunsOf([]*database.AIReport{
		{Role: "background", Trigger: aiops.TriggerStateEscalated, IncidentSeverity: "high", IncidentMembers: 2, CreatedAt: at},
		{Role: "analysis", Trigger: aiops.TriggerAutoEscalation, CreatedAt: at.Add(time.Minute)},
		{Role: "background", Trigger: "manual", CreatedAt: at.Add(2 * time.Minute)},
		{Role: "analysis", Trigger: aiops.TriggerManual, CreatedAt: at.Add(3 * time.Minute)},
		{Role: "background", Trigger: aiops.TriggerIncidentCreated, CreatedAt: at.Add(-time.Hour)},
	})
	if len(runs) != 2 || runs[0].severity != "high" || runs[0].members != 2 || !runs[0].at.Equal(at) || !runs[1].at.Equal(at.Add(-time.Hour)) {
		t.Errorf("%+v", runs)
	}
}

// timelineRepo 记下写进时间线的条目
type timelineRepo struct {
	casefiletest.MockIncidentRepo
	added []*database.AIOpsIncidentTimeline
}

func (r *timelineRepo) AddTimeline(_ context.Context, e *database.AIOpsIncidentTimeline) error {
	r.added = append(r.added, e)
	return nil
}

// 复发后再升级：刚自动调查过、没有变化时不调模型，时间线记一条为什么没查、上次在几点；
// 没复发过的（建事件、第一次升级）照常
func TestBackgroundTrigger_RecurrenceSkipsReinvestigation(t *testing.T) {
	last := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	inc := casefiletest.MakeTestIncident()
	repo := &timelineRepo{MockIncidentRepo: casefiletest.MockIncidentRepo{Incident: inc, Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}}
	reports := &casefiletest.HistoryReportRepo{Earlier: []*database.AIReport{
		{IncidentID: inc.ID, Role: "background", Trigger: aiops.TriggerStateEscalated, IncidentSeverity: "high", IncidentMembers: 3, CreatedAt: last},
	}}
	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: reports}, svc)
	bt := &backgroundTrigger{enricher: e, seen: map[autoDedupKey]time.Time{}}

	bt.processSync(triggerEvent{IncidentID: inc.ID, Severity: "high", Trigger: aiops.TriggerStateEscalated, Recurrence: 1})
	if svc.callCount.Load() != 0 {
		t.Fatalf("刚自动调查过：不应再调模型（调了 %d 次）", svc.callCount.Load())
	}
	if len(repo.added) != 1 || repo.added[0].EventType != aiops.TimelineInvestigationSkipped {
		t.Fatalf("时间线记一条：%+v", repo.added)
	}
	var d aiops.InvestigationSkip
	if err := json.Unmarshal([]byte(repo.added[0].Detail), &d); err != nil || d.Reason != aiops.InvestigationSkipInterval || !d.LastAt.Equal(last) ||
		d.AfterSeconds != model.AutoReinvestigateAfterSeconds || d.PerDay != model.AutoInvestigationsPerDay || d.Runs != 1 {
		t.Errorf("记下原因与上次的时刻：%+v %v", d, err)
	}

	// 成员变多：照常查
	repo.Entities = append(casefiletest.MakeTestEntities(), &database.AIOpsIncidentEntity{IncidentID: inc.ID, EntityKey: "default/pod/api-new"})
	bt.seen = map[autoDedupKey]time.Time{}
	bt.processSync(triggerEvent{IncidentID: inc.ID, Severity: "high", Trigger: aiops.TriggerStateEscalated, Recurrence: 2})
	if svc.callCount.Load() != 1 || len(repo.added) != 1 {
		t.Fatalf("成员变多照常查：调了 %d 次、时间线 %d 条", svc.callCount.Load(), len(repo.added))
	}
	if n := len(reports.Saved); n != 1 || reports.Saved[0].IncidentSeverity != inc.Severity || reports.Saved[0].IncidentMembers != 4 {
		t.Errorf("报告记下调查时的严重度与成员数：%+v", reports.Saved)
	}
}

// 没复发过的升级不受限（建事件后第一次升级照常查）
func TestBackgroundTrigger_FirstEscalationNotThrottled(t *testing.T) {
	inc := casefiletest.MakeTestIncident()
	repo := &timelineRepo{MockIncidentRepo: casefiletest.MockIncidentRepo{Incident: inc, Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}}
	reports := &casefiletest.HistoryReportRepo{Earlier: []*database.AIReport{
		{IncidentID: inc.ID, Role: "background", Trigger: aiops.TriggerIncidentCreated, IncidentSeverity: "high", IncidentMembers: 3, CreatedAt: time.Now().Add(-10 * time.Minute)},
	}}
	svc := newMockAIService(throttleSummary)
	bt := &backgroundTrigger{enricher: NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: reports}, svc), seen: map[autoDedupKey]time.Time{}}
	bt.processSync(triggerEvent{IncidentID: inc.ID, Severity: "high", Trigger: aiops.TriggerStateEscalated})
	if svc.callCount.Load() != 1 || len(repo.added) != 0 {
		t.Errorf("没复发过：照常查（调了 %d 次、时间线 %d 条）", svc.callCount.Load(), len(repo.added))
	}
}

// 订阅时带上这起事件复发过几次
func TestOnIncidentTransition_CarriesRecurrence(t *testing.T) {
	e := &Enricher{bgTrigger: &backgroundTrigger{queue: make(chan triggerEvent, 1)}}
	e.OnIncidentTransition(aiops.IncidentTransition{Kind: aiops.TransitionEscalated, IncidentID: "inc-1", Severity: "high", Recurrence: 2})
	if got := <-e.bgTrigger.queue; got.Recurrence != 2 {
		t.Errorf("%+v", got)
	}
}
