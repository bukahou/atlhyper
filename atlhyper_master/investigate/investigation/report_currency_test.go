package investigation

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/investigate/investigation/report/reporttest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// changingAI 深度分析：交报告之前、之后各可以让事件变一下（模拟查的几分钟里事件变了）
type changingAI struct {
	*mockAIService
	before, after func()
}

func (s *changingAI) Analyze(ctx context.Context, req *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	if s.before != nil {
		s.before()
	}
	if _, err := req.Finish.Call(ctx, req.ClusterID, casefiletest.AllowAll, []byte(reporttest.GoodReport)); err != nil {
		return nil, err
	}
	if s.after != nil {
		s.after()
	}
	return &ai.AnalyzeResult{End: ai.EndSubmitted, Finished: true, ProviderName: "p", Model: "m", InputTokens: 1000, OutputTokens: 200}, nil
}

// changingReports 判断完、写入之前让事件变一下（只一次）
type changingReports struct {
	database.AIReportRepository
	beforeWrite func()
}

func (r *changingReports) CreateIfIncident(ctx context.Context, rep *database.AIReport, mark database.IncidentMark) (bool, error) {
	if f := r.beforeWrite; f != nil {
		r.beforeWrite = nil
		f()
	}
	return r.AIReportRepository.CreateIfIncident(ctx, rep, mark)
}

// currencyFixture 一起还在异常中的事件（真库）；recover / recur 改它的状态与时间线
type currencyFixture struct {
	t     *testing.T
	db    *database.DB
	id    string
	plans *recordingPlanSink
}

func newCurrencyFixture(t *testing.T) *currencyFixture {
	t.Helper()
	f := &currencyFixture{t: t, db: casefiletest.OpenResumeDB(t), id: "inc-now", plans: &recordingPlanSink{}}
	casefiletest.CreateBudgetIncident(t, f.db, f.id)
	return f
}

func (f *currencyFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *currencyFixture) recover(at time.Time) {
	f.t.Helper()
	ctx := context.Background()
	f.must(f.db.AIOpsIncident.UpdateState(ctx, f.id, string(aiops.StateRecovery)))
	f.must(f.db.AIOpsIncident.AddTimeline(ctx, &database.AIOpsIncidentTimeline{IncidentID: f.id, Timestamp: at, EventType: aiops.TimelineRecoveryStarted, Detail: "{}"}))
}

func (f *currencyFixture) recur(at time.Time) {
	f.t.Helper()
	f.must(f.db.AIOpsIncident.RecordRecurrence(context.Background(), f.id, string(aiops.StateIncident),
		&database.AIOpsIncidentTimeline{IncidentID: f.id, Timestamp: at, EventType: aiops.TimelineRecurrence, Detail: "{}"}))
}

// investigate 查一次，返回存下的报告
func (f *currencyFixture) investigate(svc ai.AIService, reports database.AIReportRepository) *database.AIReport {
	f.t.Helper()
	e := NewEnricher(casefile.Sources{IncidentRepo: f.db.AIOpsIncident, ReportRepo: reports}, svc)
	e.SetPlanSink(f.plans)
	f.must(e.runAnalysis(context.Background(), AnalysisRequest{IncidentID: f.id, Trigger: aiops.TriggerManual, RequestedBy: "alice"}))
	rows, err := f.db.AIReport.ListByIncident(context.Background(), f.id)
	f.must(err)
	if len(rows) == 0 {
		f.t.Fatal("花了的用量照记：报告要存下")
	}
	return rows[0]
}

// 查的几分钟里事件恢复了、又开始了新的一轮（在交报告之前、交完、判断完将要写入时各一次）：报告照存（用量在），标明变成了什么，
// 不作废别的方案、不建新方案；没变、只在同一轮里反复、本来就是恢复后查的，照旧
func TestAnalysis_IncidentChangedWhileInvestigating(t *testing.T) {
	soon := time.Now().UTC().Add(time.Minute)
	recovered := func(f *currencyFixture) { f.recover(soon) }
	newRound := func(f *currencyFixture) { f.recover(soon); f.recur(soon.Add(2 * time.Hour)) }
	sameRound := func(f *currencyFixture) { f.recover(soon); f.recur(soon.Add(5 * time.Minute)) }
	closed := func(f *currencyFixture) {
		f.recover(soon)
		f.must(f.db.AIOpsIncident.Resolve(context.Background(), f.id, soon.Add(48*time.Hour), "recovered"))
	}
	for name, c := range map[string]struct {
		change func(*currencyFixture)
		want   string
	}{
		"恢复了":      {recovered, model.ReportOutdatedRecovered},
		"恢复并关闭了":   {closed, model.ReportOutdatedRecovered},
		"又开始了新的一轮": {newRound, model.ReportOutdatedRecurred},
		"同一轮里反复":   {sameRound, ""},
		"没变":       {func(*currencyFixture) {}, ""},
	} {
		for when, wire := range map[string]func(*changingAI, *changingReports, func()){
			"交报告之前": func(s *changingAI, _ *changingReports, f func()) { s.before = f },
			"交完报告":  func(s *changingAI, _ *changingReports, f func()) { s.after = f },
			"将要写入时": func(_ *changingAI, r *changingReports, f func()) { r.beforeWrite = f },
		} {
			t.Run(name+"/"+when, func(t *testing.T) {
				f := newCurrencyFixture(t)
				svc, reports := &changingAI{mockAIService: newMockAIService("")}, &changingReports{AIReportRepository: f.db.AIReport}
				wire(svc, reports, func() { c.change(f) })
				rep := f.investigate(svc, reports)
				if rep.Outdated != c.want || rep.InputTokens != 1000 || rep.EvidenceAt.IsZero() || rep.EvidenceAt.After(rep.CreatedAt) {
					t.Errorf("要标 %q、用量与取证据的时刻都在：%q %d %s", c.want, rep.Outdated, rep.InputTokens, rep.EvidenceAt)
				}
				if touched := len(f.plans.proposed) + len(f.plans.superseded); (touched == 0) != (c.want != "") {
					t.Errorf("变了的不动方案、没变的照旧：作废 %v 新建 %v", f.plans.superseded, f.plans.proposed)
				}
			})
		}
	}
}

// 恢复之后人点了再查：查的时候一直是恢复观察，照旧（不标、方案照建）
func TestAnalysis_InvestigatedAfterRecovery(t *testing.T) {
	f := newCurrencyFixture(t)
	f.recover(time.Now().UTC().Add(-time.Minute))
	if rep := f.investigate(&changingAI{mockAIService: newMockAIService("")}, f.db.AIReport); rep.Outdated != "" || len(f.plans.proposed) != 1 {
		t.Errorf("照旧：%q %v", rep.Outdated, f.plans.proposed)
	}
}

// 事件一直在变、每次判完又变：最后仍存下，按对不上处理
func TestAnalysis_IncidentKeepsChanging(t *testing.T) {
	f := newCurrencyFixture(t)
	reports := &alwaysMoved{AIReportRepository: f.db.AIReport}
	if rep := f.investigate(&changingAI{mockAIService: newMockAIService("")}, reports); rep.Outdated == "" || len(f.plans.proposed) != 0 || reports.tried != reportSaveAttempts {
		t.Errorf("存下、不建方案：%q %v 试了 %d 次", rep.Outdated, f.plans.proposed, reports.tried)
	}
}

type alwaysMoved struct {
	database.AIReportRepository
	tried int
}

func (r *alwaysMoved) CreateIfIncident(context.Context, *database.AIReport, database.IncidentMark) (bool, error) {
	r.tried++
	return false, nil
}

// 把以前的结论写给模型：上一轮的、恢复之前的各写明，还是这一轮的只写按几点查的
func TestAsOfNote(t *testing.T) {
	start := time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return start.Add(time.Duration(m) * time.Minute) }
	recoverAt := func(m int) *database.AIOpsIncidentTimeline {
		return &database.AIOpsIncidentTimeline{Timestamp: at(m), EventType: aiops.TimelineRecoveryStarted}
	}
	recurAt := func(m int) *database.AIOpsIncidentTimeline {
		return &database.AIOpsIncidentTimeline{Timestamp: at(m), EventType: aiops.TimelineRecurrence}
	}
	rep := &database.AIReport{EvidenceAt: at(5), CreatedAt: at(12)}
	for name, c := range map[string]struct {
		inc      *database.AIOpsIncident
		timeline []*database.AIOpsIncidentTimeline
		want     []string
		not      []string
	}{
		"还是这一轮": {&database.AIOpsIncident{State: "incident", StartedAt: start}, nil, []string{"按 2026-12-14T03:05"}, []string{"上一轮", "已恢复"}},
		"写完之前就恢复了": {&database.AIOpsIncident{State: "recovery", StartedAt: start}, []*database.AIOpsIncidentTimeline{recoverAt(8)},
			[]string{"03:05", "那之后事件已恢复"}, []string{"上一轮"}},
		"又开始了新的一轮": {&database.AIOpsIncident{State: "incident", StartedAt: start, Recurrence: 1}, []*database.AIOpsIncidentTimeline{recoverAt(20), recurAt(200)},
			[]string{"上一轮的结论", "06:20"}, []string{"已恢复"}},
		"新的一轮也恢复了": {&database.AIOpsIncident{State: "recovery", StartedAt: start, Recurrence: 1}, []*database.AIOpsIncidentTimeline{recoverAt(20), recurAt(200), recoverAt(230)},
			[]string{"上一轮的结论"}, nil},
	} {
		got := casefile.AsOfNote(rep, c.inc, c.timeline, time.UTC)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s：要写 %q：%s", name, w, got)
			}
		}
		for _, w := range c.not {
			if strings.Contains(got, w) {
				t.Errorf("%s：不该写 %q：%s", name, w, got)
			}
		}
	}
}
