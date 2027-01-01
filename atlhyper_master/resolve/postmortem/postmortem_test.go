package postmortem

import (
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/model_v3/testtools"
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
)

var t0 = time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)

type fakeIncidents struct{ d *aiops.IncidentDetail }

func (f *fakeIncidents) GetIncidentDetail(context.Context, string) (*aiops.IncidentDetail, error) {
	return f.d, nil
}

type fakeDeliveries struct{ list []*database.NotifyDelivery }

func (f *fakeDeliveries) List(_ context.Context, opts database.NotifyDeliveryQueryOpts) ([]*database.NotifyDelivery, error) {
	if opts.Fingerprint != "incident:inc-1" || opts.Status != database.NotifyDeliverySuccess {
		return nil, nil
	}
	return f.list, nil
}

type fakeUsers struct{}

func (fakeUsers) GetByID(_ context.Context, id int64) (*database.User, error) {
	if id == 7 {
		return &database.User{ID: 7, Username: "ops-wang", DisplayName: "王"}, nil
	}
	return nil, nil
}

type fakeDrafter struct {
	mu    sync.Mutex
	calls int
	err   error
	block chan struct{}
}

func (f *fakeDrafter) DraftPostmortem(_ context.Context, _ string, times model.PostmortemTimes, _ *toolbase.Actor) (*model.DraftedPostmortem, error) {
	if f.block != nil {
		<-f.block
	}
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return &model.DraftedPostmortem{Model: "m1", Sections: model.PostmortemSections{Summary: "库内存超限", Improvements: []string{"早点告警"}},
		ActionItems: []model.PostmortemActionItem{{Text: "加告警条件"}}}, nil
}

type fakeLevel struct{ level int }

func (f fakeLevel) AutoModelCallsAllowed(context.Context) (bool, error) {
	return model.HandlingAt(f.level).AutoModelCalls, nil
}

func detail(state aiops.EntityState, sev string) *aiops.IncidentDetail {
	d := &aiops.IncidentDetail{Incident: aiops.Incident{ID: "inc-1", ClusterID: "c1", State: state, Severity: sev,
		StartedAt: t0, CreatedAt: t0.Add(2 * time.Minute), DurationS: 900}}
	d.Timeline = []*aiops.IncidentTimeline{
		{EventType: aiops.TimelineClaimed, Timestamp: t0.Add(12 * time.Minute)},
		{EventType: aiops.TimelineClaimed, Timestamp: t0.Add(9 * time.Minute)},
	}
	return d
}

func newService(t *testing.T, d *aiops.IncidentDetail, drafter Drafter, level int) (*Service, *database.DB) {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	s := NewPostmortemService(Deps{Repo: db.Postmortems, Incidents: &fakeIncidents{d: d},
		Deliveries: &fakeDeliveries{list: []*database.NotifyDelivery{{Kind: "repeat", UpdatedAt: t0.Add(7 * time.Minute)}, {Kind: "firing", UpdatedAt: t0.Add(5 * time.Minute)}}},
		Users:      fakeUsers{}, Drafter: drafter, Level: fakeLevel{level: level}})
	s.now = func() time.Time { return t0.Add(time.Hour) }
	t.Cleanup(s.Stop)
	return s, db
}

func secs(p *int64) int64 {
	if p == nil {
		return -1
	}
	return *p
}

func TestComputeTimes(t *testing.T) {
	d := detail(aiops.StateRecovery, "critical")
	tm := computeTimes(d, t0.Add(5*time.Minute))
	if secs(tm.DetectSeconds) != 120 || secs(tm.NotifySeconds) != 180 || secs(tm.AckSeconds) != 240 || secs(tm.RecoverSeconds) != 780 {
		t.Errorf("四个时间：%d %d %d %d", secs(tm.DetectSeconds), secs(tm.NotifySeconds), secs(tm.AckSeconds), secs(tm.RecoverSeconds))
	}
	active := detail(aiops.StateIncident, "critical")
	if tm := computeTimes(active, time.Time{}); tm.NotifySeconds != nil || tm.AckSeconds != nil || tm.RecoverSeconds != nil {
		t.Errorf("没发通知、没恢复：只有发现 %+v", tm)
	}
}

// 没人认领时，以第一次批准方案（人批准的；AtlHyper 按白名单自己执行的不算有人接手）的时刻算接手；有认领时仍按认领
func TestComputeTimes_AckByFirstPlanApproval(t *testing.T) {
	approved := func(at time.Duration, actor string) *aiops.IncidentTimeline {
		detail, _ := json.Marshal(aiops.PlanStepDetail{PlanID: "p", Change: "set_resources", Actor: actor})
		return &aiops.IncidentTimeline{EventType: aiops.TimelinePlanApproved, Timestamp: t0.Add(at), Detail: string(detail)}
	}
	d := detail(aiops.StateRecovery, "critical")
	d.Timeline = []*aiops.IncidentTimeline{approved(6*time.Minute, model.PlanActorSystem), approved(11*time.Minute, "bob"), approved(8*time.Minute, "alice")}
	if tm := computeTimes(d, t0.Add(5*time.Minute)); secs(tm.AckSeconds) != 180 {
		t.Errorf("没人认领：按第一次（人）批准方案算接手，要 180 秒（5 分钟通知 → 8 分钟 alice 批准），实际 %d", secs(tm.AckSeconds))
	}
	d.Timeline = append(d.Timeline, &aiops.IncidentTimeline{EventType: aiops.TimelineClaimed, Timestamp: t0.Add(10 * time.Minute)})
	if tm := computeTimes(d, t0.Add(5*time.Minute)); secs(tm.AckSeconds) != 300 {
		t.Errorf("有人认领时按认领：要 300 秒，实际 %d", secs(tm.AckSeconds))
	}
	d.Timeline = []*aiops.IncidentTimeline{approved(6*time.Minute, model.PlanActorSystem)}
	if tm := computeTimes(d, t0.Add(5*time.Minute)); tm.AckSeconds != nil {
		t.Errorf("只有 AtlHyper 自己执行的方案：没人接手，实际 %d", secs(tm.AckSeconds))
	}
}

func TestPostmortem_DefaultsWithoutWriting(t *testing.T) {
	s, db := newService(t, detail(aiops.StateRecovery, "medium"), nil, 1)
	p, err := s.Get(context.Background(), "inc-1")
	if err != nil || p.Status != model.PostmortemSkipped || p.Required || !p.Ready || secs(p.Times.NotifySeconds) != 180 {
		t.Fatalf("中等严重度默认不需要：%+v %v", p, err)
	}
	if row, _ := db.Postmortems.Get(context.Background(), "inc-1"); row != nil {
		t.Error("读不写库")
	}
}

// 计划内的中断不管多严重都不需要复盘（原因是计划内）：不调模型、不写库；恢复过、之后转成正常故障的，再恢复时照平时的规则起草
func TestPostmortem_Expected(t *testing.T) {
	d := detail(aiops.StateIncident, "critical")
	d.Expected = &aiops.IncidentExpected{Kind: aiops.ExpectedKindRollout, Label: "web", Until: t0}
	dr := &fakeDrafter{}
	s, db := newService(t, d, dr, 1)
	ctx := context.Background()
	skipped := func(step string, ready bool) {
		t.Helper()
		p, err := s.Get(ctx, "inc-1")
		if err != nil || p.Status != model.PostmortemSkipped || p.Required || p.Ready != ready || p.AutoSkipped == nil || p.AutoSkipped.Reason != model.PostmortemSkipExpected {
			t.Errorf("%s：%+v %v", step, p, err)
		}
	}
	skipped("还没恢复", false)
	recovered := aiops.IncidentTransition{Kind: aiops.TransitionRecoveryStarted, IncidentID: "inc-1", ReachedIncident: true}
	d.State = aiops.StateRecovery
	planned := recovered
	planned.Expected = &aiops.ExpectedInterruption{Kind: aiops.ExpectedKindRollout, Label: "web", Until: t0}
	s.OnIncidentTransition(planned)
	s.wg.Wait()
	skipped("按计划恢复了", true)
	if row, err := db.Postmortems.Get(ctx, "inc-1"); err != nil || row != nil || dr.calls != 0 {
		t.Errorf("不写库、不调模型：%+v %v，%d 次", row, err, dr.calls)
	}

	overdue := t0.Add(12 * time.Minute)
	d.Expected.OverdueAt = &overdue
	if p, err := s.Get(ctx, "inc-1"); err != nil || p.Status != model.PostmortemNone || !p.Required || p.AutoSkipped != nil {
		t.Errorf("转成正常故障后：%+v %v", p, err)
	}
	s.OnIncidentTransition(recovered)
	s.wg.Wait()
	if p, err := s.Get(ctx, "inc-1"); err != nil || p.Status != model.PostmortemDraft || dr.calls != 1 {
		t.Errorf("再恢复时起草：%+v %v，%d 次", p, err, dr.calls)
	}
}

func TestPostmortem_EditConfirm(t *testing.T) {
	s, _ := newService(t, detail(aiops.StateStable, "critical"), nil, 1)
	ctx := context.Background()
	owner := int64(7)
	upd := model.PostmortemUpdate{Sections: &model.PostmortemSections{Summary: "库内存超限"}, ActionItems: []model.PostmortemActionItem{
		{Text: "启用条件", OwnerUserID: &owner, Link: &model.PostmortemLink{Kind: "alert_condition", Ref: "cond-3"}}}}
	p, err := s.Update(ctx, "inc-1", upd)
	if err != nil || p.Status != model.PostmortemDraft || p.ActionItems[0].OwnerName != "王" {
		t.Fatalf("写了正文成为待确认：%+v %v", p, err)
	}
	bad := int64(99)
	upd.ActionItems[0].OwnerUserID = &bad
	if _, err := s.Update(ctx, "inc-1", upd); !errors.Is(err, model.ErrPostmortemInvalid) {
		t.Errorf("负责人不存在：%v", err)
	}
	if p, err = s.Confirm(ctx, "inc-1", "alice"); err != nil || p.Status != model.PostmortemConfirmed || p.ConfirmedBy != "alice" || p.ConfirmedAt == "" {
		t.Fatalf("确认：%+v %v", p, err)
	}
	if _, err := s.Skip(ctx, "inc-1", "alice"); !errors.Is(err, model.ErrPostmortemState) {
		t.Errorf("确认后不能再改：%v", err)
	}
}

func TestPostmortem_NotReady(t *testing.T) {
	s, _ := newService(t, detail(aiops.StateIncident, "critical"), &fakeDrafter{}, 1)
	if _, err := s.Draft(context.Background(), "inc-1", toolbase.UserActor(7, "alice", 2), false); !errors.Is(err, model.ErrPostmortemState) {
		t.Errorf("事件还在进行：不能起草 %v", err)
	}
	s2, _ := newService(t, nil, nil, 1)
	if _, err := s2.Get(context.Background(), "inc-1"); !errors.Is(err, model.ErrPostmortemNotFound) {
		t.Errorf("没有这起事件：%v", err)
	}
}

func TestPostmortem_AutoDraftOnRecovery(t *testing.T) {
	dr := &fakeDrafter{}
	s, _ := newService(t, detail(aiops.StateRecovery, "critical"), dr, 1)
	s.OnIncidentTransition(aiops.IncidentTransition{Kind: aiops.TransitionRecoveryStarted, IncidentID: "inc-1", ReachedIncident: true})
	s.wg.Wait()
	p, err := s.Get(context.Background(), "inc-1")
	if err != nil || p.Status != model.PostmortemDraft || p.Sections.Summary != "库内存超限" || p.DraftedBy == nil || p.DraftedBy.Model != "m1" || dr.calls != 1 {
		t.Fatalf("恢复后自动起草：%+v %v calls=%d", p, err, dr.calls)
	}
}

func TestPostmortem_Level0DoesNotDraft(t *testing.T) {
	dr := &fakeDrafter{}
	s, _ := newService(t, detail(aiops.StateRecovery, "critical"), dr, 0)
	s.OnIncidentTransition(aiops.IncidentTransition{Kind: aiops.TransitionRecoveryStarted, IncidentID: "inc-1", ReachedIncident: true})
	s.wg.Wait()
	if dr.calls != 0 {
		t.Errorf("0 档不自动起草：%d", dr.calls)
	}
}

func TestPostmortem_DraftFailureAndBusy(t *testing.T) {
	dr := &fakeDrafter{err: &llm.KindError{Kind: llm.ErrKindRateLimited}, block: make(chan struct{})}
	s, _ := newService(t, detail(aiops.StateRecovery, "critical"), dr, 1)
	ctx := context.Background()
	p, err := s.Draft(ctx, "inc-1", toolbase.UserActor(7, "alice", 2), false)
	if err != nil || !p.Drafting {
		t.Fatalf("开始起草：%+v %v", p, err)
	}
	if _, err := s.Draft(ctx, "inc-1", toolbase.UserActor(7, "alice", 2), false); !errors.Is(err, model.ErrPostmortemDrafting) {
		t.Errorf("同时只起草一份：%v", err)
	}
	close(dr.block)
	s.wg.Wait()
	if p, _ = s.Get(ctx, "inc-1"); p.Drafting || p.DraftError != "ai_rate_limited" || p.Status != model.PostmortemNone {
		t.Errorf("失败记下原因，状态不变：%+v", p)
	}
}

// 起草期间人改了正文、或标了「这次不需要」：新稿不覆盖
func TestPostmortem_DraftDoesNotOverwriteHumanChanges(t *testing.T) {
	for name, act := range map[string]func(s *Service, ctx context.Context) error{
		"改了正文": func(s *Service, ctx context.Context) error {
			_, err := s.Update(ctx, "inc-1", model.PostmortemUpdate{Sections: &model.PostmortemSections{Summary: "人写的"}})
			return err
		},
		"标了不需要": func(s *Service, ctx context.Context) error {
			_, err := s.Skip(ctx, "inc-1", "alice")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			dr := &fakeDrafter{block: make(chan struct{})}
			s, _ := newService(t, detail(aiops.StateRecovery, "critical"), dr, 1)
			ctx := context.Background()
			if _, err := s.Draft(ctx, "inc-1", toolbase.UserActor(7, "alice", 2), false); err != nil {
				t.Fatal(err)
			}
			if err := act(s, ctx); err != nil {
				t.Fatal(err)
			}
			close(dr.block)
			s.wg.Wait()
			p, _ := s.Get(ctx, "inc-1")
			if p.Sections.Summary == "库内存超限" {
				t.Errorf("新稿覆盖了人的改动：%+v", p)
			}
			if name == "标了不需要" && p.Status != model.PostmortemSkipped {
				t.Errorf("「不需要」被改回：%s", p.Status)
			}
		})
	}
}

// 按严重度默认「不需要复盘」的事件：人点了起草就存下这份稿（原来存之前看到状态是「不需要」就丢掉）
func TestPostmortem_DraftOnDefaultSkipped(t *testing.T) {
	dr := &fakeDrafter{}
	s, _ := newService(t, detail(aiops.StateRecovery, "medium"), dr, 1)
	ctx := context.Background()
	if p, _ := s.Get(ctx, "inc-1"); p.Status != model.PostmortemSkipped {
		t.Fatalf("中等严重度默认不需要复盘：%s", p.Status)
	}
	if _, err := s.Draft(ctx, "inc-1", toolbase.UserActor(7, "alice", 2), false); err != nil {
		t.Fatal(err)
	}
	s.wg.Wait()
	p, _ := s.Get(ctx, "inc-1")
	if p.Status != model.PostmortemDraft || p.Sections.Summary != "库内存超限" || dr.calls != 1 {
		t.Errorf("稿子存下、状态成稿：%+v", p)
	}
}

type fakeReports struct{ list []*database.AIReport }

func (f fakeReports) ListByIncident(context.Context, string) ([]*database.AIReport, error) {
	return f.list, nil
}

// 起草之后又有了新的调查结论：草稿标「可能过时」；之前的调查不算，没交结论的调查不算
func TestPostmortem_DraftStaleAfterNewInvestigation(t *testing.T) {
	s, _ := newService(t, detail(aiops.StateRecovery, "critical"), &fakeDrafter{}, 1)
	s.OnIncidentTransition(aiops.IncidentTransition{Kind: aiops.TransitionRecoveryStarted, IncidentID: "inc-1", ReachedIncident: true})
	s.wg.Wait()
	drafted := s.now()
	s.reports = fakeReports{list: []*database.AIReport{
		{Role: "analysis", Findings: `{"rootCause":{}}`, CreatedAt: drafted.Add(-time.Hour)},
		{Role: "analysis", CreatedAt: drafted.Add(time.Hour)},
	}}
	if p, _ := s.Get(context.Background(), "inc-1"); p.DraftStale {
		t.Errorf("没有更新的结论：%+v", p.DraftedBy)
	}
	s.reports = fakeReports{list: append(s.reports.(fakeReports).list, &database.AIReport{Role: "analysis", Findings: `{"rootCause":{}}`, CreatedAt: drafted.Add(time.Minute)})}
	if p, _ := s.Get(context.Background(), "inc-1"); !p.DraftStale {
		t.Errorf("起草之后有了新结论：%+v", p.DraftedBy)
	}
}

// 同一时刻一起出问题的一组：只自动起草代表的复盘；其余的不自动起草，复盘位置写复盘在代表那一起；人仍可以在这一起起草
func TestPostmortem_CoGroupOnlyRepresentativeDrafts(t *testing.T) {
	member := detail(aiops.StateRecovery, "critical")
	member.CoGroup = &aiops.IncidentCoGroup{ID: "inc-rep", Size: 3, Kind: model.CoGroupKindRelease}
	dr := &fakeDrafter{}
	s, _ := newService(t, member, dr, 1)
	s.OnIncidentTransition(aiops.IncidentTransition{Kind: aiops.TransitionRecoveryStarted, IncidentID: "inc-1", ReachedIncident: true})
	s.wg.Wait()
	p, err := s.Get(context.Background(), "inc-1")
	if err != nil || dr.calls != 0 || p.Status != model.PostmortemNone || p.GroupedWith != "inc-rep" || p.GroupKind != model.CoGroupKindRelease {
		t.Fatalf("组员不自动起草、写明复盘在代表那一起与组的种类：%+v %v calls=%d", p, err, dr.calls)
	}
	if _, err := s.Draft(context.Background(), "inc-1", toolbase.Actor{}, false); err != nil {
		t.Fatalf("人点起草不受限：%v", err)
	}
	s.wg.Wait()
	if dr.calls != 1 {
		t.Errorf("人点的起草照常：%d", dr.calls)
	}

	rep := detail(aiops.StateRecovery, "critical")
	rep.CoGroup = &aiops.IncidentCoGroup{ID: "inc-1", Representative: true, Size: 3}
	dr2 := &fakeDrafter{}
	s2, _ := newService(t, rep, dr2, 1)
	s2.OnIncidentTransition(aiops.IncidentTransition{Kind: aiops.TransitionRecoveryStarted, IncidentID: "inc-1", ReachedIncident: true})
	s2.wg.Wait()
	if p, _ := s2.Get(context.Background(), "inc-1"); dr2.calls != 1 || p.GroupedWith != "" || p.GroupKind != "" {
		t.Errorf("代表照常自动起草：calls=%d %+v", dr2.calls, p)
	}
}

// 主体在测试工具名单命名空间里的事件：恢复时补记录，但不自动起草（人可以手动起草）；名单外的照常（阳性对照见上一条）
func TestPostmortem_TestToolSubjectNotAutoDrafted(t *testing.T) {
	dr := &fakeDrafter{}
	d := detail(aiops.StateRecovery, "critical")
	d.Subject, d.SubjectNamespace = "example-testing/deployment/tool", "example-testing"
	s, _ := newService(t, d, dr, 1)
	s.testTools = testtools.List{Namespaces: testtools.Namespaces{"example-testing"}}
	s.OnIncidentTransition(aiops.IncidentTransition{Kind: aiops.TransitionRecoveryStarted, IncidentID: "inc-1", ReachedIncident: true})
	s.wg.Wait()
	if dr.calls != 0 {
		t.Errorf("主体在名单里的不自动起草：%d", dr.calls)
	}
	if p, err := s.Draft(context.Background(), "inc-1", toolbase.UserActor(7, "alice", 2), false); err != nil || !p.Drafting {
		t.Errorf("人手动起草照常：%+v %v", p, err)
	}
	s.wg.Wait()
}

// 按依赖路径归到源头下的一起：不自动起草，复盘位置写在源头那一起（linkedTo）；人仍可以在这一起起草；没归到源头下的照常自动起草
func TestPostmortem_LinkedMemberNotAutoDrafted(t *testing.T) {
	member := detail(aiops.StateRecovery, "critical")
	member.RootIncidentID = "inc-root"
	dr := &fakeDrafter{}
	s, _ := newService(t, member, dr, 1)
	s.OnIncidentTransition(aiops.IncidentTransition{Kind: aiops.TransitionRecoveryStarted, IncidentID: "inc-1", ReachedIncident: true})
	s.wg.Wait()
	p, err := s.Get(context.Background(), "inc-1")
	if err != nil || dr.calls != 0 || p.Status != model.PostmortemNone || p.LinkedTo != "inc-root" {
		t.Fatalf("归到源头下的不自动起草、写明复盘在源头：%+v %v calls=%d", p, err, dr.calls)
	}
	if _, err := s.Draft(context.Background(), "inc-1", toolbase.Actor{}, false); err != nil {
		t.Fatalf("人点起草不受限：%v", err)
	}
	s.wg.Wait()
	if dr.calls != 1 {
		t.Errorf("人点的起草照常：%d", dr.calls)
	}

	dr2 := &fakeDrafter{}
	s2, _ := newService(t, detail(aiops.StateRecovery, "critical"), dr2, 1)
	s2.OnIncidentTransition(aiops.IncidentTransition{Kind: aiops.TransitionRecoveryStarted, IncidentID: "inc-1", ReachedIncident: true})
	s2.wg.Wait()
	if p, _ := s2.Get(context.Background(), "inc-1"); dr2.calls != 1 || p.LinkedTo != "" {
		t.Errorf("没归到源头下的照常自动起草：calls=%d %+v", dr2.calls, p)
	}
}
