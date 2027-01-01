package investigation

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/changes/record"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// fakeChanges 变更记录：照查询的种类与时间给（与变更时间线同一个口径）
type fakeChanges struct {
	items []model.ChangeItem
	err   error
	asked []model.ChangeListQuery
}

func (f *fakeChanges) ListChanges(_ context.Context, q model.ChangeListQuery) (*model.ChangeListResponse, error) {
	f.asked = append(f.asked, q)
	if f.err != nil {
		return nil, f.err
	}
	out := &model.ChangeListResponse{Items: []model.ChangeItem{}}
	for _, it := range f.items {
		at, _ := time.Parse(time.RFC3339, it.At)
		if (len(q.Kinds) == 0 || slices.Contains(q.Kinds, it.Kind)) && !at.Before(q.From) && at.Before(q.To) {
			out.Items = append(out.Items, it)
		}
	}
	return out, nil
}

// freshFixture 一起 03:00 开立的事件（成员 checkout，信号 Pod 重启），03:00 自动深度分析过一次（把握 0.8、有证实了的判断）。
// after 在升级之前改动库或变更记录
func freshFixture(t *testing.T, id string) (*dedupFixture, *fakeChanges) {
	t.Helper()
	f := newDedupFixture(t, id, "off", "medium")
	ch := &fakeChanges{}
	f.e.SetChanges(ch)
	f.addMember("shop/pod/checkout-1")
	f.addSignal("shop/pod/checkout-1", "restart_count", f.now())
	f.fire(0, aiops.TriggerIncidentCreated, "high")
	if n := f.svc.analyses.Load(); n != 1 {
		t.Fatalf("开立那次应查（深度分析 %d 次）", n)
	}
	return f, ch
}

// now 夹具现在的时刻。报告的时刻是真钟：夹具的钟在每次触发时推到真钟上（见 escalate）
func (f *dedupFixture) now() time.Time { return time.Now().UTC() }

// escalate 上一次深度分析之后 after 时升级
func (f *dedupFixture) escalate(after time.Duration, sev string) {
	f.t.Helper()
	f.clock = f.now().Add(after)
	f.bt.processSync(triggerEvent{IncidentID: f.id, Severity: sev, Trigger: aiops.TriggerStateEscalated})
	if _, ok := f.e.AnalysisStatus(f.id); ok {
		waitAnalysisDone(f.t, f.e, f.id)
	}
}

func (f *dedupFixture) addMember(key string) {
	f.t.Helper()
	if err := f.db.AIOpsIncident.AddEntity(context.Background(), &database.AIOpsIncidentEntity{IncidentID: f.id, EntityKey: key, EntityType: "pod"}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *dedupFixture) addSignal(key, metric string, at time.Time) {
	f.t.Helper()
	if err := f.db.AIOpsIncident.UpsertSignal(context.Background(), &database.AIOpsIncidentSignal{IncidentID: f.id, EntityKey: key, Metric: metric,
		FirstSeen: at, LastSeen: at, Hits: 1, MaxScore: 0.9}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *dedupFixture) reused() []aiops.InvestigationSkip {
	f.t.Helper()
	rows, err := f.db.AIOpsIncident.GetTimeline(context.Background(), f.id)
	if err != nil {
		f.t.Fatal(err)
	}
	var out []aiops.InvestigationSkip
	for _, r := range rows {
		var d aiops.InvestigationSkip
		if r.EventType == aiops.TimelineInvestigationSkipped && json.Unmarshal([]byte(r.Detail), &d) == nil && d.Reason == aiops.InvestigationSkipFreshConclusion {
			out = append(out, d)
		}
	}
	return out
}

// 开立时深度分析过，6 分钟后升级、这期间没有新的信号种类、受影响对象与变更：不再查一遍，时间线记一条（沿用哪一份、把握、上一份用了多少）；
// 严重度跟着升了也一样（同样的证据）；只记一条
func TestFreshConclusion_EscalationReusesConclusion(t *testing.T) {
	f, ch := freshFixture(t, "inc-f1")
	f.escalate(6*time.Minute, "critical")
	if n := f.svc.analyses.Load(); n != 1 {
		t.Fatalf("没有新的证据，升级不该再查（深度分析 %d 次）", n)
	}
	f.escalate(7*time.Minute, "critical")
	skips := f.reused()
	if len(skips) != 1 {
		t.Fatalf("时间线应记一条沿用：%+v", skips)
	}
	reports, _ := f.db.AIReport.ListByIncident(context.Background(), f.id)
	s := skips[0]
	if !s.LastAt.Equal(reports[0].CreatedAt.UTC().Truncate(time.Second)) || s.ConfidencePct != 80 || s.Trigger != aiops.TriggerStateEscalated {
		t.Errorf("沿用的依据：%+v（报告在 %s）", s, reports[0].CreatedAt)
	}
	if len(ch.asked) == 0 || slices.Contains(ch.asked[0].Kinds, record.KindCronJobStarted) || slices.Contains(ch.asked[0].Kinds, record.KindJobFinished) {
		t.Errorf("要查过变更，定时任务照常跑不算变更：%+v", ch.asked)
	}
	// 人点的不受影响
	if !f.e.TriggerAnalysis(AnalysisRequest{IncidentID: f.id, Trigger: aiops.TriggerManual, RequestedBy: "alice"}) {
		t.Fatal("人点的照常开始")
	}
	waitAnalysisDone(t, f.e, f.id)
	if n := f.svc.analyses.Load(); n != 2 {
		t.Errorf("人点的应查（深度分析 %d 次）", n)
	}
}

// 有新的情况（或说不清有没有）就照常查
func TestFreshConclusion_NewEvidenceInvestigates(t *testing.T) {
	inShop := func(kind string, at time.Time) model.ChangeItem {
		return model.ChangeItem{Kind: kind, At: at.Format(time.RFC3339), Entity: model.ChangeEntity{Key: "shop/deployment/checkout"}}
	}
	cases := map[string]func(f *dedupFixture, ch *fakeChanges){
		"新的信号种类": func(f *dedupFixture, _ *fakeChanges) {
			f.addSignal("shop/pod/checkout-1", "error_rate", f.now().Add(3*time.Minute))
		},
		"同命名空间有新的发布": func(f *dedupFixture, ch *fakeChanges) {
			ch.items = append(ch.items, inShop(record.KindRollout, f.now().Add(3*time.Minute)))
		},
		"节点上的新变更": func(f *dedupFixture, ch *fakeChanges) {
			it := inShop(record.KindNodeRebooted, f.now().Add(3*time.Minute))
			it.Entity.Key = "_cluster/node/worker-1"
			ch.items = append(ch.items, it)
		},
		"变更读不到":   func(_ *dedupFixture, ch *fakeChanges) { ch.err = errors.New("库忙") },
		"没接上变更记录": func(f *dedupFixture, _ *fakeChanges) { f.e.SetChanges(nil) },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			f, ch := freshFixture(t, "inc-f2")
			change(f, ch)
			f.escalate(6*time.Minute, "high")
			if n := f.svc.analyses.Load(); n != 2 {
				t.Errorf("应照常再查（深度分析 %d 次）", n)
			}
			if s := f.reused(); len(s) != 0 {
				t.Errorf("没沿用就不记：%+v", s)
			}
		})
	}
}

// 从那一次查到现在没恢复过、也没有新的情况：把握不高、又有几个 Pod 这样、又牵连了谁，都沿用，初步看法也不再做
func TestFreshConclusion_SameThingStillGoingOn(t *testing.T) {
	cases := map[string]func(f *dedupFixture, ch *fakeChanges){
		"同一种信号出在新的对象上": func(f *dedupFixture, _ *fakeChanges) {
			f.addSignal("shop/pod/cart-1", "restart_count", f.now().Add(3*time.Minute))
		},
		"成员变多": func(f *dedupFixture, _ *fakeChanges) { f.addMember("shop/pod/cart-1") },
		"新的被连带的对象": func(f *dedupFixture, _ *fakeChanges) {
			if _, err := f.db.AIOpsIncident.UpsertImpact(context.Background(), &database.AIOpsIncidentImpact{IncidentID: f.id, ClusterID: "cluster-1",
				EntityKey: "shop/service/web", Kind: "service", Via: "shop/service/checkout", Edge: "calls", Source: "caller_edge",
				FirstSeen: f.now().Add(3 * time.Minute), LastSeen: f.now().Add(3 * time.Minute)}, 50); err != nil {
				f.t.Fatal(err)
			}
		},
		"上一份把握不高": func(f *dedupFixture, _ *fakeChanges) {
			f.editReport(func(v *model.InvestigationFindings) { v.Confidence = 0.6 })
		},
		"上一份没有证实了的判断": func(f *dedupFixture, _ *fakeChanges) {
			f.editReport(func(v *model.InvestigationFindings) { v.Confirmed = nil })
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			f, ch := freshFixture(t, "inc-f5")
			change(f, ch)
			putBudget(t, f.db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "low"})
			f.escalate(6*time.Minute, "high")
			if deep, quick := f.svc.analyses.Load(), f.svc.callCount.Load(); deep != 1 || quick != 0 {
				t.Errorf("应沿用上一份（深度分析 %d 次，初步看法又做了 %d 次）", deep, quick)
			}
			if s := f.reused(); len(s) != 1 {
				t.Errorf("时间线应记一条沿用：%+v", s)
			}
		})
	}
}

// editReport 改最近那份报告的结构化结论
func (f *dedupFixture) editReport(edit func(*model.InvestigationFindings)) {
	f.t.Helper()
	reports, err := f.db.AIReport.ListByIncident(context.Background(), f.id)
	if err != nil || len(reports) == 0 {
		f.t.Fatal(err, len(reports))
	}
	var v model.InvestigationFindings
	if err := json.Unmarshal([]byte(reports[0].Findings), &v); err != nil {
		f.t.Fatal(err)
	}
	edit(&v)
	b, _ := json.Marshal(v)
	r := *reports[0]
	r.ID, r.Findings, r.CreatedAt = 0, string(b), r.CreatedAt.Add(time.Second)
	if err := f.db.AIReport.Create(context.Background(), &r); err != nil {
		f.t.Fatal(err)
	}
}

// 不相干的变更（别的命名空间的、照常跑的定时任务）不算新的证据
func TestFreshConclusion_UnrelatedChangesIgnored(t *testing.T) {
	f, ch := freshFixture(t, "inc-f3")
	at := f.now().Add(3 * time.Minute).Format(time.RFC3339)
	ch.items = []model.ChangeItem{
		{Kind: record.KindRollout, At: at, Entity: model.ChangeEntity{Key: "lab/deployment/other"}},
		{Kind: record.KindCronJobStarted, At: at, Entity: model.ChangeEntity{Key: "shop/cronjob/nightly"}},
	}
	f.escalate(6*time.Minute, "high")
	if n := f.svc.analyses.Load(); n != 1 || len(f.reused()) != 1 {
		t.Errorf("不相干的变更不算新证据（深度分析 %d 次，沿用 %d 条）", n, len(f.reused()))
	}
}

// 判断本身的几条界线：太旧（超过自动重查的间隔）、上一轮的、报告之后又复发且严重度更高的都不沿用；
// 报告是查了一阵才交的，按开始查的时刻看之后有没有新的证据
func TestFreshConclusion_Limits(t *testing.T) {
	t0 := time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	good := conclusionState{
		report: &database.AIReport{CreatedAt: t0.Add(2 * time.Minute), DurationMs: 60_000, IncidentSeverity: "high", IncidentMembers: 1,
			Findings: `{"confidence":0.9,"confirmed":[{"statement":"x","basis":"y"}]}`},
		roundStart: t0, segmentStart: t0, severity: "critical", members: 1,
		signals: []*database.AIOpsIncidentSignal{{EntityKey: "shop/pod/a", Metric: "restart_count", FirstSeen: t0}},
	}
	with := func(edit func(*conclusionState)) conclusionState {
		s := good
		r := *good.report
		s.report = &r
		edit(&s)
		return s
	}
	now := t0.Add(8 * time.Minute)
	cases := map[string]struct {
		s     conclusionState
		at    time.Time
		reuse bool
	}{
		"没有新的证据":        {good, now, true},
		"超过自动重查间隔":      {good, t0.Add(2*time.Minute + model.AutoReinvestigateAfterSeconds*time.Second), false},
		"上一轮的结论":        {with(func(s *conclusionState) { s.roundStart, s.segmentStart = t0.Add(5*time.Minute), t0.Add(5*time.Minute) }), now, false},
		"同一轮里又复发、严重度更高": {with(func(s *conclusionState) { s.segmentStart = t0.Add(5 * time.Minute) }), now, false},
		"同一轮里又复发、严重度没变": {with(func(s *conclusionState) { s.segmentStart, s.severity = t0.Add(5*time.Minute), "high" }), now, true},
		"查的过程中才出现的信号": {with(func(s *conclusionState) {
			s.signals = append(slices.Clone(s.signals), &database.AIOpsIncidentSignal{EntityKey: "shop/pod/a", Metric: "error_rate", FirstSeen: t0.Add(90 * time.Second)})
		}), now, false},
		"同一轮里又复发、把握不高": {with(func(s *conclusionState) {
			s.segmentStart, s.severity = t0.Add(5*time.Minute), "high"
			s.report.Findings = `{"confidence":0.6,"confirmed":[{"statement":"x","basis":"y"}]}`
		}), now, false},
		"同一轮里又复发、成员变多": {with(func(s *conclusionState) { s.segmentStart, s.severity, s.members = t0.Add(5*time.Minute), "high", 2 }), now, false},
		"查完才认出是哪一处共用的依赖在拖累它": {with(func(s *conclusionState) {
			s.blamed = &aiops.DependencyBlame{Name: "orders-db", Since: t0.Add(3 * time.Minute)}
		}), now, false},
		"查的时候就知道是那一处依赖": {with(func(s *conclusionState) { s.blamed = &aiops.DependencyBlame{Name: "orders-db", Since: t0} }), now, true},
		"旧的文字报告":        {with(func(s *conclusionState) { s.report.Findings = "" }), now, false},
		"没有报告":          {with(func(s *conclusionState) { s.report = nil }), now, false},
	}
	for name, c := range cases {
		if got := c.s.stillHolds(c.at); got != c.reuse {
			t.Errorf("%s：沿用 = %v，应为 %v", name, got, c.reuse)
		}
	}
}

// 组员加入后的重查是因为有了新的受影响对象（在别的几起里）：不受这条限制
func TestFreshConclusion_RegroupNotAffected(t *testing.T) {
	f, _ := freshFixture(t, "inc-f4")
	if !f.bt.maybeTriggerAnalysisAs(triggerEvent{IncidentID: f.id, Severity: "high"}, aiops.TriggerAutoRegroup) {
		t.Error("组员加入后的重查照常")
	}
	waitAnalysisDone(t, f.e, f.id)
}

// 给模型的时间线写清沿用了哪一份、依据是什么
func TestTimelineText_FreshConclusion(t *testing.T) {
	detail, _ := json.Marshal(aiops.InvestigationSkip{Reason: aiops.InvestigationSkipFreshConclusion, Trigger: aiops.TriggerStateEscalated,
		LastAt: time.Date(2026, 12, 14, 3, 2, 0, 0, time.UTC), ConfidencePct: 90})
	got := timelineText(&database.AIOpsIncidentTimeline{EventType: aiops.TimelineInvestigationSkipped, Detail: string(detail)})
	for _, want := range []string{"升级", "沿用", "2026-12-14T03:02:00Z", "90%", "没有新的"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q：%s", want, got)
		}
	}
}
