package investigation

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

var holdOpened = time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)

// fakeDetails 事件详情（与事件页同一份）：按事件号给
type fakeDetails map[string]*aiops.IncidentDetail

func (f fakeDetails) GetIncidentDetail(_ context.Context, id string) (*aiops.IncidentDetail, error) {
	return f[id], nil
}

// holdDetail 到点时的样子：clearing = 风险已回落在确认中；activeSeconds 累计异常
func holdDetail(id string, clearing bool, activeSeconds int64) *aiops.IncidentDetail {
	d := &aiops.IncidentDetail{Incident: aiops.Incident{ID: id, ClusterID: "cluster-1", State: aiops.StateIncident, Severity: "critical",
		StartedAt: holdOpened, CreatedAt: holdOpened, DurationS: activeSeconds}}
	d.ActiveSeconds = activeSeconds
	if clearing {
		d.Clearing = aiops.NewIncidentClearing(holdOpened.Add(30*time.Second), holdOpened.Add(630*time.Second), holdOpened.Add(2*time.Minute))
	}
	return d
}

// holdHarness 一起 06:00 开立的事件、摘要与深度分析都开着自动；触发器先等 2 分钟，时钟与到点都由测试手动推
type holdHarness struct {
	db      *database.DB
	e       *Enricher
	bt      *backgroundTrigger
	details fakeDetails
	clock   time.Time
	waits   []time.Duration
	due     []triggerEvent
}

func newHoldHarness(t *testing.T, id string) *holdHarness {
	t.Helper()
	db := openResumeDB(t)
	if err := db.AIOpsIncident.CreateIncident(context.Background(), &database.AIOpsIncident{ID: id, ClusterID: "cluster-1", State: "incident", Severity: "critical",
		Subject: "_cluster/host/shop.example.com", Source: database.IncidentSourceDetector, DetectorKey: "probe_unreachable", StartedAt: holdOpened, CreatedAt: holdOpened}); err != nil {
		t.Fatal(err)
	}
	putBudget(t, db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "medium"})
	putBudget(t, db, analysisAuto("high", "auto"))
	svc, _ := routedAI(t, db)
	h := &holdHarness{db: db, e: NewEnricher(db.AIOpsIncident, db.AIReport, svc), details: fakeDetails{}, clock: holdOpened.Add(5 * time.Second)}
	h.e.SetIncidentDetails(h.details)
	h.bt = budgetTrigger(h.e, db)
	h.bt.analysisHold = 2 * time.Minute
	h.bt.now = func() time.Time { return h.clock }
	h.bt.scheduleDue = func(wait time.Duration, evt triggerEvent) {
		h.waits = append(h.waits, wait)
		h.due = append(h.due, evt)
	}
	return h
}

// fireDue 推到点（开立后 2 分钟），把排着的那次交给工作协程处理
func (h *holdHarness) fireDue(t *testing.T) {
	t.Helper()
	if len(h.due) != 1 {
		t.Fatalf("应排着一次到点的深度分析：%d", len(h.due))
	}
	h.clock = holdOpened.Add(2 * time.Minute)
	evt := h.due[0]
	h.due = nil
	h.bt.processSync(evt)
}

func quickSkipsOf(t *testing.T, db *database.DB, id string) []aiops.InvestigationSkip {
	t.Helper()
	rows, err := db.AIOpsIncident.GetTimeline(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var out []aiops.InvestigationSkip
	for _, row := range rows {
		var s aiops.InvestigationSkip
		if row.EventType == aiops.TimelineInvestigationSkipped && json.Unmarshal([]byte(row.Detail), &s) == nil && s.Reason == aiops.InvestigationSkipQuickRecovery {
			out = append(out, s)
		}
	}
	return out
}

func backgroundReportsOf(t *testing.T, db *database.DB, id string) int {
	t.Helper()
	reports, err := db.AIReport.ListByIncident(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range reports {
		if r.Role == ai.RoleBackground {
			n++
		}
	}
	return n
}

// 开立 30 秒就回落的：摘要照常马上做；深度分析排到开立后 2 分钟，到点风险已回落、累计异常 30 秒 ⇒ 不做，时间线记一条（码与参数）
func TestAnalysisHold_QuickRecoverySkipsDeepAnalysis(t *testing.T) {
	h := newHoldHarness(t, "inc-q")
	h.bt.processSync(triggerEvent{IncidentID: "inc-q", Severity: "critical", Trigger: aiops.TriggerIncidentCreated, At: holdOpened})
	if _, ok := h.e.AnalysisStatus("inc-q"); ok {
		t.Fatal("开立时不马上做深度分析")
	}
	if backgroundReportsOf(t, h.db, "inc-q") != 1 {
		t.Fatal("摘要照常马上做")
	}
	if len(h.waits) != 1 || h.waits[0] != 115*time.Second {
		t.Fatalf("从开立算等 2 分钟（开立后 5 秒处理，还要等 115 秒）：%v", h.waits)
	}
	h.details["inc-q"] = holdDetail("inc-q", true, 30)
	h.fireDue(t)
	if _, ok := h.e.AnalysisStatus("inc-q"); ok {
		t.Fatal("很快自己恢复的不做深度分析")
	}
	skips := quickSkipsOf(t, h.db, "inc-q")
	if len(skips) != 1 || skips[0].WaitSeconds != 120 || skips[0].LimitSeconds != model.PostmortemQuickRecoverySeconds || skips[0].ActiveSeconds != 30 {
		t.Fatalf("时间线记一条很快自己恢复：%+v", skips)
	}
}

// 持续 3 分钟的（到点还没回落）照常做深度分析；回落了但累计异常够 5 分钟（复发过）、有人认领过的也照常做。都不记那一条
func TestAnalysisHold_StillActiveRunsDeepAnalysis(t *testing.T) {
	cases := map[string]*aiops.IncidentDetail{
		"到点还没回落":      holdDetail("inc-a", false, 120),
		"回落但累计够 5 分钟": holdDetail("inc-a", true, model.PostmortemQuickRecoverySeconds),
	}
	claimed := holdDetail("inc-a", true, 30)
	claimed.Timeline = []*aiops.IncidentTimeline{{EventType: aiops.TimelineClaimed}}
	cases["有人认领过"] = claimed
	for name, d := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHoldHarness(t, "inc-a")
			h.bt.processSync(triggerEvent{IncidentID: "inc-a", Severity: "critical", Trigger: aiops.TriggerIncidentCreated, At: holdOpened})
			h.details["inc-a"] = d
			h.fireDue(t)
			if _, ok := h.e.AnalysisStatus("inc-a"); !ok {
				t.Fatal("照常做深度分析")
			}
			waitAnalysisDone(t, h.e, "inc-a")
			if s := quickSkipsOf(t, h.db, "inc-a"); len(s) != 0 {
				t.Fatalf("不记很快自己恢复：%+v", s)
			}
		})
	}
}

// 对照：等的期间人点深度分析，马上开始（不等、不看很快自己恢复）
func TestAnalysisHold_ManualNotHeld(t *testing.T) {
	h := newHoldHarness(t, "inc-m")
	h.bt.processSync(triggerEvent{IncidentID: "inc-m", Severity: "critical", Trigger: aiops.TriggerIncidentCreated, At: holdOpened})
	if !h.e.TriggerAnalysis(AnalysisRequest{IncidentID: "inc-m", Trigger: aiops.TriggerManual, RequestedBy: "ops-a"}) {
		t.Fatal("人点的马上开始")
	}
	if _, ok := h.e.AnalysisStatus("inc-m"); !ok {
		t.Fatal("人点的马上开始")
	}
	waitAnalysisDone(t, h.e, "inc-m")
	h.details["inc-m"] = holdDetail("inc-m", false, 120)
	h.fireDue(t)
	if job, _ := h.e.AnalysisStatus("inc-m"); job.RequestedBy != "ops-a" {
		t.Fatalf("人点过的，到点不再自动做：%+v", job)
	}
}

// 开立已过 2 分钟才到的触发（同一时刻组的代表等完窗口、开立很久后才升级）不再另等，马上判；已回落、很快恢复的同样不做
func TestAnalysisHold_PastDueJudgedAtOnce(t *testing.T) {
	h := newHoldHarness(t, "inc-p")
	h.clock = holdOpened.Add(3 * time.Minute)
	h.details["inc-p"] = holdDetail("inc-p", true, 30)
	h.bt.processSync(triggerEvent{IncidentID: "inc-p", Severity: "critical", Trigger: aiops.TriggerStateEscalated})
	if len(h.due) != 0 {
		t.Fatal("过了点不再排")
	}
	if _, ok := h.e.AnalysisStatus("inc-p"); ok || len(quickSkipsOf(t, h.db, "inc-p")) != 1 {
		t.Fatal("已回落、很快恢复的不做深度分析，记一条")
	}
	h2 := newHoldHarness(t, "inc-p2")
	h2.clock = holdOpened.Add(10 * time.Minute)
	h2.details["inc-p2"] = holdDetail("inc-p2", false, 600)
	h2.bt.processSync(triggerEvent{IncidentID: "inc-p2", Severity: "critical", Trigger: aiops.TriggerStateEscalated})
	if _, ok := h2.e.AnalysisStatus("inc-p2"); !ok {
		t.Fatal("还在出问题的马上做")
	}
	waitAnalysisDone(t, h2.e, "inc-p2")
}

// 同一起事件排着一次时，又来的触发（升级）不另排：到点只判一次
func TestAnalysisHold_OnePendingPerIncident(t *testing.T) {
	h := newHoldHarness(t, "inc-o")
	h.bt.processSync(triggerEvent{IncidentID: "inc-o", Severity: "high", Trigger: aiops.TriggerIncidentCreated, At: holdOpened})
	h.clock = holdOpened.Add(40 * time.Second)
	h.bt.processSync(triggerEvent{IncidentID: "inc-o", Severity: "critical", Trigger: aiops.TriggerSeverityRaised, FromSeverity: "medium", At: h.clock})
	if len(h.due) != 1 {
		t.Fatalf("只排一次：%d", len(h.due))
	}
	h.details["inc-o"] = holdDetail("inc-o", false, 120)
	h.fireDue(t)
	if _, ok := h.e.AnalysisStatus("inc-o"); !ok {
		t.Fatal("到点照常做")
	}
	waitAnalysisDone(t, h.e, "inc-o")
}

// 等的期间主控重启：排着的那次只在内存里。重启后按库里推（有这次的摘要、没有自动的深度分析、时间线没记过没调查）重新排到点，
// 按开立时刻算还要等多久；已有自动的深度分析、或已记过很快自己恢复的不再排
func TestAnalysisHold_ResumedAfterRestart(t *testing.T) {
	h := newHoldHarness(t, "inc-r")
	ctx := context.Background()
	for _, id := range []string{"inc-done", "inc-noted"} {
		if err := h.db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: id, ClusterID: "cluster-1", State: "incident", Severity: "critical",
			Subject: "_cluster/host/" + id + ".example.com", Source: database.IncidentSourceDetector, DetectorKey: "probe_unreachable", StartedAt: holdOpened, CreatedAt: holdOpened}); err != nil {
			t.Fatal(err)
		}
	}
	report := func(id, role, trigger string) {
		if err := h.db.AIReport.Create(ctx, &database.AIReport{IncidentID: id, ClusterID: "cluster-1", Role: role, Trigger: trigger, Summary: "s", CreatedAt: holdOpened.Add(10 * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	report("inc-r", ai.RoleBackground, aiops.TriggerIncidentCreated)
	report("inc-done", ai.RoleBackground, aiops.TriggerIncidentCreated)
	report("inc-done", ai.RoleAnalysis, aiops.TriggerAutoEscalation)
	report("inc-noted", ai.RoleBackground, aiops.TriggerIncidentCreated)
	h.e.recordSkip(ctx, "inc-noted", holdOpened.Add(2*time.Minute), aiops.InvestigationSkip{Reason: aiops.InvestigationSkipQuickRecovery})

	h.clock = holdOpened.Add(50 * time.Second) // 开立后 50 秒重启
	h.e.bgTrigger = h.bt
	h.e.resumeDueAnalyses(ctx, mustRecent(t, h.db), h.clock, map[string]bool{})
	if len(h.due) != 1 || h.due[0].IncidentID != "inc-r" || h.waits[0] != 70*time.Second {
		t.Fatalf("只重新排 inc-r、按开立时刻还要等 70 秒：%v %v", h.due, h.waits)
	}
	h.details["inc-r"] = holdDetail("inc-r", false, 120)
	h.fireDue(t)
	if _, ok := h.e.AnalysisStatus("inc-r"); !ok {
		t.Fatal("到点还没回落的照常做深度分析")
	}
	waitAnalysisDone(t, h.e, "inc-r")
}

func mustRecent(t *testing.T, db *database.DB) []*database.AIOpsIncident {
	t.Helper()
	rows, err := db.AIOpsIncident.ListForCoGroups(context.Background(), holdOpened.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	return rows
}
