package investigation

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/investigate/investigation/report/reporttest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// dedupAI 摘要照 mockAIService；深度分析像真的模型一样交一份结论，并数调了几次
type dedupAI struct {
	*mockAIService
	analyses atomic.Int64
}

func (d *dedupAI) Analyze(ctx context.Context, req *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	d.analyses.Add(1)
	if _, err := req.Finish.Call(ctx, req.ClusterID, casefiletest.AllowAll, []byte(reporttest.GoodReport)); err != nil {
		return nil, err
	}
	return &ai.AnalyzeResult{End: ai.EndSubmitted, Finished: true, ProviderName: "p", Model: "m"}, nil
}

// dedupFixture 一起事件、真库、模拟时钟；background / analysis 为两个用途的自动触发门槛（off = 不做）
type dedupFixture struct {
	t     *testing.T
	db    *database.DB
	svc   *dedupAI
	e     *Enricher
	bt    *backgroundTrigger
	clock time.Time
	id    string
}

func newDedupFixture(t *testing.T, id, background, analysis string) *dedupFixture {
	t.Helper()
	db := casefiletest.OpenResumeDB(t)
	casefiletest.CreateBudgetIncident(t, db, id)
	putBudget(t, db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: background})
	putBudget(t, db, analysisAuto(analysis, "auto"))
	svc := &dedupAI{mockAIService: newMockAIService(throttleSummary)}
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)
	e.cooldown = 0 // 只看自动调查的去重：摘要自己的冷却另有测试
	f := &dedupFixture{t: t, db: db, svc: svc, e: e, bt: budgetTrigger(e, db), clock: time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC), id: id}
	f.bt.now = func() time.Time { return f.clock }
	return f
}

// fire 在开始后 at 时触发一次，等摘要与深度分析都做完
func (f *dedupFixture) fire(at time.Duration, trigger, sev string) {
	f.t.Helper()
	f.clock = time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC).Add(at)
	f.bt.processSync(triggerEvent{IncidentID: f.id, Severity: sev, Trigger: trigger})
	if _, ok := f.e.AnalysisStatus(f.id); ok {
		waitAnalysisDone(f.t, f.e, f.id)
	}
}

// calls 调了几次模型：摘要 + 深度分析
func (f *dedupFixture) calls() int64 { return f.svc.callCount.Load() + f.svc.analyses.Load() }

// sameTriggerSkips 时间线上「同一种触发刚查过」的几条
func (f *dedupFixture) sameTriggerSkips() []aiops.InvestigationSkip {
	f.t.Helper()
	rows, err := f.db.AIOpsIncident.GetTimeline(context.Background(), f.id)
	if err != nil {
		f.t.Fatal(err)
	}
	var out []aiops.InvestigationSkip
	for _, r := range rows {
		if r.EventType != aiops.TimelineInvestigationSkipped {
			continue
		}
		var d aiops.InvestigationSkip
		if err := json.Unmarshal([]byte(r.Detail), &d); err != nil {
			f.t.Fatal(err)
		}
		if d.Reason == aiops.InvestigationSkipSameTrigger {
			out = append(out, d)
		}
	}
	return out
}

// 开立后 4 分钟升级：两种触发不互相挡，两次都查
func TestAutoDedup_EscalationWithinWindowStillInvestigated(t *testing.T) {
	f := newDedupFixture(t, "inc-d1", "off", "medium")
	f.fire(0, aiops.TriggerIncidentCreated, "high")
	if n := f.svc.analyses.Load(); n != 1 {
		t.Fatalf("开立那次应查（深度分析 %d 次）", n)
	}
	f.fire(4*time.Minute, aiops.TriggerStateEscalated, "high")
	if n := f.svc.analyses.Load(); n != 2 {
		t.Errorf("开立后 4 分钟升级也应查（深度分析 %d 次）", n)
	}
	if s := f.sameTriggerSkips(); len(s) != 0 {
		t.Errorf("没被挡下，时间线不记：%+v", s)
	}
}

// 同一种触发 5 分钟内来两次：第二次被挡，时间线记一条（为什么、上次在几点）；同一个窗口里再来也只记这一条
func TestAutoDedup_SameTriggerBlockedAndNotedOnce(t *testing.T) {
	f := newDedupFixture(t, "inc-d2", "off", "medium")
	start := time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	f.fire(0, aiops.TriggerStateEscalated, "high")
	f.fire(2*time.Minute, aiops.TriggerStateEscalated, "high")
	f.fire(3*time.Minute, aiops.TriggerStateEscalated, "high")
	if n := f.svc.analyses.Load(); n != 1 {
		t.Errorf("同一种触发 5 分钟内只查一次（深度分析 %d 次）", n)
	}
	skips := f.sameTriggerSkips()
	if len(skips) != 1 {
		t.Fatalf("被挡下时时间线记一条、同一个窗口只记一条：%+v", skips)
	}
	d := skips[0]
	if !d.LastAt.Equal(start) || d.Trigger != aiops.TriggerStateEscalated || d.AfterSeconds != int(autoDedupWindow.Seconds()) {
		t.Errorf("记下上次的时刻、哪一种触发、间隔：%+v", d)
	}
	want := "这次升级没有再自动调查：同一种触发 " + fmt.Sprintf("%d 分钟", int(autoDedupWindow.Minutes())) + " 内刚自动调查过（上次在 2026-12-14T03:00:00Z）"
	if got := casefile.TimelineText(&database.AIOpsIncidentTimeline{EventType: aiops.TimelineInvestigationSkipped, Detail: mustJSON(t, d)}); got != want {
		t.Errorf("给模型的时间线：%q，want %q", got, want)
	}
}

// 没调模型的那一次（没到门槛）不占去重：开立时严重度没到门槛，4 分钟后同一起升级到门槛照查；
// 同一种触发也一样（开立没到门槛，1 分钟后开立的重新判断到了门槛照查）
func TestAutoDedup_NoCallDoesNotOccupyWindow(t *testing.T) {
	t.Run("开立没到门槛、4 分钟后升级", func(t *testing.T) {
		f := newDedupFixture(t, "inc-d3", "medium", "medium")
		f.fire(0, aiops.TriggerIncidentCreated, "low")
		if n := f.calls(); n != 0 {
			t.Fatalf("没到门槛不调模型（%d 次）", n)
		}
		f.fire(4*time.Minute, aiops.TriggerStateEscalated, "medium")
		if n := f.svc.analyses.Load(); n != 1 {
			t.Errorf("升级到门槛应照查（深度分析 %d 次）", n)
		}
	})
	t.Run("同一种触发：第一次没到门槛", func(t *testing.T) {
		f := newDedupFixture(t, "inc-d4", "medium", "medium")
		f.fire(0, aiops.TriggerIncidentCreated, "low")
		f.fire(time.Minute, aiops.TriggerIncidentCreated, "high")
		if n := f.svc.analyses.Load(); n != 1 {
			t.Errorf("第一次没调模型，不占去重（深度分析 %d 次）", n)
		}
		if s := f.sameTriggerSkips(); len(s) != 0 {
			t.Errorf("没被挡下，时间线不记：%+v", s)
		}
	})
}

// 开立时严重度低（只做了摘要，没到深度分析的门槛），4 分钟后升级时到了门槛：升级那次的深度分析照做，不被开立那次挡掉
func TestAutoDedup_SummaryOnlyOpenThenEscalationAnalyzed(t *testing.T) {
	f := newDedupFixture(t, "inc-d5", "low", "medium")
	f.fire(0, aiops.TriggerIncidentCreated, "low")
	if s, a := f.svc.callCount.Load(), f.svc.analyses.Load(); s != 1 || a != 0 {
		t.Fatalf("开立：摘要 1 次、深度分析 0 次，实际 %d / %d", s, a)
	}
	f.fire(4*time.Minute, aiops.TriggerStateEscalated, "medium")
	if a := f.svc.analyses.Load(); a != 1 {
		t.Errorf("升级到门槛：深度分析照做（%d 次）", a)
	}
}

// 阳性对照：5 分钟外的同种触发照查；之后的窗口里再被挡下，另记一条（每个窗口一条）
func TestAutoDedup_SameTriggerAfterWindowRunsAgain(t *testing.T) {
	f := newDedupFixture(t, "inc-d6", "off", "medium")
	f.fire(0, aiops.TriggerStateEscalated, "high")
	f.fire(2*time.Minute, aiops.TriggerStateEscalated, "high")
	f.fire(5*time.Minute+10*time.Second, aiops.TriggerStateEscalated, "high")
	if n := f.svc.analyses.Load(); n != 2 {
		t.Fatalf("5 分钟外的同种触发照查（深度分析 %d 次）", n)
	}
	f.fire(6*time.Minute, aiops.TriggerStateEscalated, "high")
	if s := f.sameTriggerSkips(); len(s) != 2 || !s[1].LastAt.After(s[0].LastAt) {
		t.Errorf("两个窗口各记一条：%+v", s)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
