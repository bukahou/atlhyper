package investigation

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/budget"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// switchGate 能改的档位
type switchGate struct{ watchOnly atomic.Bool }

func (g *switchGate) AutoModelCallsAllowed(context.Context) (bool, error) {
	return !g.watchOnly.Load(), nil
}

// queueAI 同 gatedAI，另能让深度分析的额度用完
type queueAI struct {
	*gatedAI
	exhausted atomic.Bool
}

func (s *queueAI) RouteRole(_ context.Context, role string) (*ai.RoleRoute, error) {
	if s.exhausted.Load() {
		return nil, &ai.BudgetExhaustedError{BudgetExhaustion: aiops.BudgetExhaustion{Role: role, Period: budget.PeriodDaily}}
	}
	return &ai.RoleRoute{}, nil
}

// queueFixture 真库、名额 1：第 1 起在查，第 2 起（id）在排队
type queueFixture struct {
	t    *testing.T
	db   *database.DB
	e    *Enricher
	bt   *backgroundTrigger
	svc  *queueAI
	gate *switchGate
	id   string
	// details 事件详情：第二起到点时还没回落
	details casefiletest.FakeDetails
}

func newQueueFixture(t *testing.T) *queueFixture {
	t.Helper()
	db := casefiletest.OpenResumeDB(t)
	casefiletest.CreateBudgetIncident(t, db, "inc-first")
	casefiletest.CreateBudgetIncident(t, db, "inc-queued")
	putBudget(t, db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "off"})
	putBudget(t, db, analysisAuto("medium", "auto"))
	svc := &queueAI{gatedAI: &gatedAI{mockAIService: newMockAIService(""), release: make(chan struct{}, 4)}}
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)
	e.SetMaxAutoInvestigations(1)
	f := &queueFixture{t: t, db: db, e: e, bt: budgetTrigger(e, db), svc: svc, gate: &switchGate{}, id: "inc-queued"}
	f.details = casefiletest.FakeDetails{f.id: casefiletest.HoldDetail(f.id, false, 90)}
	e.SetIncidentDetails(f.details)
	e.SetAutoModelGate(f.gate)
	t.Cleanup(e.Stop)
	f.bt.processSync(triggerEvent{IncidentID: "inc-first", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
	eventually(t, "第一起在查", func() bool { return svc.now.Load() == 1 })
	f.bt.analysisHold = time.Second // 开立已过一分钟：到点，马上判
	f.bt.processSync(triggerEvent{IncidentID: f.id, Severity: "high", Trigger: aiops.TriggerIncidentCreated})
	if job, _ := e.AnalysisStatus(f.id); job.QueuedBehind != 1 {
		t.Fatalf("第二起应在排队：%+v", job)
	}
	return f
}

func (f *queueFixture) skips() []string {
	f.t.Helper()
	rows, err := f.db.AIOpsIncident.GetTimeline(context.Background(), f.id)
	if err != nil {
		f.t.Fatal(err)
	}
	var out []string
	for _, r := range rows {
		var d aiops.InvestigationSkip
		if r.EventType == aiops.TimelineInvestigationSkipped && json.Unmarshal([]byte(r.Detail), &d) == nil {
			out = append(out, d.Reason)
		}
	}
	return out
}

// 排队时情况变了（改成只看、触发方式改成手动、过了定时窗口、门槛改高、额度用完、事件关闭）：轮到时不调模型，
// 时间线写明为什么没查，也不再显示成在排队、不当成没查完；没变的照查（对照）
func TestQueuedInvestigation_RecheckedWhenItsTurnComes(t *testing.T) {
	outside := func() (string, string) { // 一个不含现在的窗口
		now := time.Now().UTC()
		return now.Add(2 * time.Hour).Format("15:04"), now.Add(3 * time.Hour).Format("15:04")
	}
	cases := map[string]struct {
		change func(f *queueFixture)
		reason string
	}{
		"没变":   {func(*queueFixture) {}, ""},
		"改成只看": {func(f *queueFixture) { f.gate.watchOnly.Store(true) }, aiops.InvestigationSkipQueueAutoOff},
		"改成手动": {func(f *queueFixture) { putBudget(f.t, f.db, analysisAuto("medium", "manual")) }, aiops.InvestigationSkipQueueNotDue},
		"过了定时窗口": {func(f *queueFixture) {
			b := analysisAuto("medium", "schedule")
			b.ScheduleStartTime, b.ScheduleEndTime = outside()
			putBudget(f.t, f.db, b)
		}, aiops.InvestigationSkipQueueNotDue},
		"自动触发关了":  {func(f *queueFixture) { putBudget(f.t, f.db, analysisAuto("off", "auto")) }, aiops.InvestigationSkipQueueNotDue},
		"额度用完":    {func(f *queueFixture) { f.svc.exhausted.Store(true) }, aiops.InvestigationSkipBudget},
		"很快自己恢复了": {func(f *queueFixture) { f.details[f.id] = casefiletest.HoldDetail(f.id, true, 90) }, aiops.InvestigationSkipQuickRecovery},
		"事件关闭": {func(f *queueFixture) {
			if err := f.db.AIOpsIncident.Resolve(context.Background(), f.id, time.Now().UTC(), aiops.CloseReasonRecovered); err != nil {
				f.t.Fatal(err)
			}
		}, aiops.InvestigationSkipQueueClosed},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newQueueFixture(t)
			c.change(f)
			f.svc.release <- struct{}{}
			if c.reason == "" {
				eventually(t, "轮到的照查", func() bool { return f.svc.total.Load() == 2 && f.svc.now.Load() == 1 })
				f.svc.release <- struct{}{}
				if s := f.skips(); len(s) != 0 {
					t.Errorf("照查的不记没查：%v", s)
				}
				return
			}
			eventually(t, "不再显示成在排队", func() bool { _, ok := f.e.AnalysisStatus(f.id); return !ok })
			if n := f.svc.total.Load(); n != 1 {
				t.Errorf("轮到时已不该查，还是调了模型：一共 %d 次", n)
			}
			if s := f.skips(); len(s) != 1 || s[0] != c.reason {
				t.Errorf("时间线应写明为什么没查：%v，应为 %s", s, c.reason)
			}
			if failed, err := f.e.LatestAnalysisFailure(context.Background(), f.id); err != nil || failed != nil {
				t.Errorf("没开始的不算没查完：%+v %v", failed, err)
			}
			// 名额还回来了：之后的照常轮到
			f.gate.watchOnly.Store(false)
			if !f.e.TriggerAnalysis(autoRequest("inc-first")) {
				t.Error("名额应已还回")
			}
			eventually(t, "之后的照查", func() bool { return f.svc.total.Load() == 2 })
			f.svc.release <- struct{}{}
		})
	}
}

// 排着的那次正在核对时人点了：归人点的那次，不记没查
func TestQueuedInvestigation_ManualWinsOverRefusal(t *testing.T) {
	f := newQueueFixture(t)
	f.gate.watchOnly.Store(true)
	if !f.e.TriggerAnalysis(AnalysisRequest{IncidentID: f.id, Trigger: aiops.TriggerManual, RequestedBy: "alice"}) {
		t.Fatal("排队时人点了应马上开始")
	}
	f.svc.release <- struct{}{}
	f.svc.release <- struct{}{}
	eventually(t, "都结束", func() bool { return f.svc.now.Load() == 0 && f.svc.total.Load() == 2 })
	if job, ok := f.e.AnalysisStatus(f.id); !ok || job.RequestedBy != "alice" {
		t.Errorf("状态应是人点的那次：%+v", job)
	}
	if s := f.skips(); len(s) != 0 {
		t.Errorf("人点的查了，不该写没查：%v", s)
	}
}
