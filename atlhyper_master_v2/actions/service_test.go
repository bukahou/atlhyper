package actions

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

type fakeCmds struct {
	mu    sync.Mutex
	reqs  []*model.CreateCommandRequest
	fail  bool
	err   error // 等结果时的错误（如超时）
	block bool  // 一直等到 ctx 取消（模拟停机）
	// createErr 下发时的错误（指令没下发）；waited 等过几次结果
	createErr error
	waited    int
	// onCreate 每建一条指令调一次（在锁里，只能做不阻塞的事）：测试用它当卡点
	onCreate func()
	// failCode fail 时回报的失败类别（空 = 旧版 Agent 不带）
	failCode string
}

func (f *fakeCmds) CreateCommand(_ context.Context, req *model.CreateCommandRequest) (*model.CreateCommandResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, req)
	if f.onCreate != nil {
		f.onCreate()
	}
	if f.createErr != nil {
		return nil, f.createErr
	}
	return &model.CreateCommandResponse{CommandID: req.CommandID, Status: "pending"}, nil
}

func (f *fakeCmds) WithdrawCommand(string) {}

func (f *fakeCmds) WaitCommandResult(ctx context.Context, cmdID string, _ time.Duration) (*command.Result, error) {
	f.mu.Lock()
	f.waited++
	f.mu.Unlock()
	if f.block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	if f.fail {
		return &command.Result{CommandID: cmdID, Success: false, Error: "boom", Code: f.failCode}, nil
	}
	return &command.Result{CommandID: cmdID, Success: true}, nil
}

type fakeSnaps struct {
	mu   sync.Mutex
	snap *cluster.ClusterSnapshot
}

func (f *fakeSnaps) GetSnapshot(string) (*cluster.ClusterSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snap, nil
}

func deploySnap(available int32, memLimit string) *cluster.ClusterSnapshot {
	replicas := int32(2)
	return &cluster.ClusterSnapshot{Deployments: []cluster.Deployment{{
		Summary:  cluster.DeploymentSummary{Name: "db", Namespace: "data", Replicas: replicas, Updated: replicas, Available: available, Unavailable: replicas - available},
		Spec:     cluster.DeploymentSpec{Replicas: &replicas},
		Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "postgres", Image: "postgres:16", Limits: map[string]string{"memory": memLimit}}}},
	}}}
}

func scaleChange(n int32) *model.PlanChange {
	return &model.PlanChange{Kind: model.ChangeScale, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}, Replicas: &n}
}

func memChange(limit string) *model.PlanChange {
	return &model.PlanChange{Kind: model.ChangeSetResources, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}, Container: "postgres", Limits: map[string]string{"memory": limit}}
}

type fakePolicy struct{ p PlanPolicy }

func (f *fakePolicy) PlanPolicy(context.Context) (PlanPolicy, error) { return f.p, nil }

type fakeAudit struct {
	mu   sync.Mutex
	logs []*database.AuditLog
}

func (f *fakeAudit) Create(_ context.Context, l *database.AuditLog) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logs = append(f.logs, l)
	return nil
}

// activityLog 记下发给监听者的每一步（执行在后台协程里，要加锁）
type activityLog struct {
	mu   sync.Mutex
	list []aiops.IncidentActivity
	// waiting 「有方案在等人批准」的几次，与别的分开记
	waiting []aiops.IncidentActivity
}

func (l *activityLog) add(a aiops.IncidentActivity) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if a.Kind == aiops.ActivityPlanWaiting {
		l.waiting = append(l.waiting, a)
		return
	}
	l.list = append(l.list, a)
}

// kinds 各步的「种类/说明代码」
func (l *activityLog) kinds() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []string{}
	for _, a := range l.list {
		out = append(out, string(a.Kind)+"/"+a.Plan.Code)
	}
	return out
}

type harness struct {
	db        *database.DB
	activity  *activityLog
	incidents *fakeIncidents
	svc       *PlanService
	cmds      *fakeCmds
	snaps     *fakeSnaps
	policy    *fakePolicy
	audit     *fakeAudit
	records   *fakeIncidentRecords // 后端自己记下的：inc-1 的主体是 data/db，成员有 data/web
	clock     time.Time
}

// tickAndSettle 跑一轮观察，等这一轮在后台等结果的都有了结论
func tickAndSettle(s *PlanService) {
	s.tick()
	s.wg.Wait()
}

func newHarness(t *testing.T) *harness {
	db := dbForTest(t)
	h := &harness{cmds: &fakeCmds{}, snaps: &fakeSnaps{snap: deploySnap(2, "512Mi")}, policy: &fakePolicy{p: PlanPolicy{Propose: true}},
		audit: &fakeAudit{}, incidents: &fakeIncidents{}, clock: time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)}
	h.db = db
	h.svc = NewPlanService(db.ActionPlans, h.cmds, h.snaps, h.incidents, h.policy, h.audit)
	h.activity = &activityLog{}
	h.svc.SubscribeActivity(h.activity.add)
	h.svc.now = func() time.Time { return h.clock }
	h.records = &fakeIncidentRecords{incidents: map[string]*database.AIOpsIncident{"inc-1": {ID: "inc-1", Subject: "data/deployment/db"}},
		members: map[string][]string{"inc-1": {"data/deployment/web"}}}
	h.svc.SetAutoGuard(AutoGuard{Records: h.records, Graph: h.records})
	t.Cleanup(h.svc.Stop)
	return h
}

func (h *harness) propose(t *testing.T, c *model.PlanChange) *model.ActionPlan {
	t.Helper()
	ctx := context.Background()
	h.clock = h.clock.Add(time.Second) // 列表按建立时间倒序：让新建的排在最前
	if err := h.svc.ProposeFromReport(ctx, "c1", "inc-1", 7, []model.InvestigationProposal{
		{Title: "只是建议，没有改动"},
		{Title: "不合格的改动", Change: &model.PlanChange{Kind: "scale", Target: model.PlanTarget{Kind: "StatefulSet", Namespace: "data", Name: "db"}}},
		{Title: "调大内存", Rationale: "估算要 800Mi", Change: c},
	}); err != nil {
		t.Fatal(err)
	}
	list, err := plansIn(h.svc, ctx, "c1", "inc-1")
	if err != nil || len(list) == 0 {
		t.Fatalf("建方案：%v %v", list, err)
	}
	return list[0]
}

func (h *harness) approveAndWait(t *testing.T, id string) *model.ActionPlan {
	t.Helper()
	if _, err := h.svc.Approve(context.Background(), id, model.PlanActor{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	h.svc.wg.Wait() // 等后台执行
	p, _ := h.svc.Get(context.Background(), id)
	return p
}

func TestPlan_ProposeOnlyValidChanges(t *testing.T) {
	h := newHarness(t)
	p := h.propose(t, memChange("1Gi"))
	list, _ := plansIn(h.svc, context.Background(), "c1", "inc-1")
	if len(list) != 1 || p.Status != model.PlanProposed || p.Source != "investigation" || p.ReportID != 7 || len(p.Criteria) != 2 || p.WatchSeconds != 600 || !p.Reversible {
		t.Errorf("只建合格的那一条：%d 条，%+v", len(list), p)
	}
}

// 容量页按给定改动建方案：记在点的人名下；同一对象已有同一来源、没结束的方案时返回它
func TestPlan_ProposeChange(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	p, err := h.svc.ProposeChange(ctx, "c1", model.PlanSourceCapacity, *memChange("768Mi"), "alice")
	if err != nil || p.Status != model.PlanProposed || p.Source != model.PlanSourceCapacity || p.IncidentID != "" || p.Steps[0].Actor != "alice" {
		t.Fatalf("建方案：%+v %v", p, err)
	}
	again, err := h.svc.ProposeChange(ctx, "c1", model.PlanSourceCapacity, *memChange("640Mi"), "bob")
	if err != nil || again.ID != p.ID {
		t.Errorf("同一对象没结束的方案不重复建：%+v %v", again, err)
	}
	if _, err := h.svc.ProposeChange(ctx, "c1", model.PlanSourceCapacity, model.PlanChange{Kind: "scale", Target: model.PlanTarget{Kind: "StatefulSet", Namespace: "data", Name: "db"}}, "alice"); err == nil {
		t.Error("不合格的改动要拒绝")
	}
	if _, err := h.svc.Keep(ctx, p.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	if fresh, _ := h.svc.ProposeChange(ctx, "c1", model.PlanSourceCapacity, *memChange("640Mi"), "alice"); fresh.ID == p.ID {
		t.Error("原来那个已结束（只要方案）：可以再建")
	}
}

func TestPlan_ApproveWatchSucceed(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	if p.Status != model.PlanWatching || p.ApprovedBy != "alice" || p.Before == nil || p.Before.Limits["memory"] != "512Mi" {
		t.Fatalf("批准后：%+v", p)
	}
	if req := h.cmds.reqs[0]; req.Action != command.ActionSetResources || req.Source != command.SourceWeb || req.TargetName != "db" || req.Params["container"] != "postgres" {
		t.Errorf("下发的指令：%+v", req)
	}
	// 同一对象上已有方案在观察：再批准一个要拒
	other := h.propose(t, memChange("2Gi"))
	if _, err := h.svc.Approve(context.Background(), other.ID, model.PlanActor{Name: "bob"}); !errors.Is(err, model.ErrPlanTargetBusy) {
		t.Errorf("同一对象互斥：%v", err)
	}
	// 改动生效了：快照里内存上限已是 1Gi
	h.snaps.mu.Lock()
	h.snaps.snap = deploySnap(2, "1Gi")
	h.snaps.mu.Unlock()
	// 观察期没到不判
	h.clock = h.clock.Add(5 * time.Minute)
	tickAndSettle(h.svc)
	if p, _ := h.svc.Get(context.Background(), p.ID); p.Status != model.PlanWatching {
		t.Errorf("观察期没到：%s", p.Status)
	}
	h.clock = h.clock.Add(6 * time.Minute)
	tickAndSettle(h.svc)
	p, _ = h.svc.Get(context.Background(), p.ID)
	if p.Status != model.PlanSucceeded || p.Steps[len(p.Steps)-1].Code != model.PlanCodeCriteriaMet {
		t.Errorf("达标：%+v", p)
	}
	// 只在有了结果时通知一次（人批准的那一步不通知）
	if got := h.activity.kinds(); len(got) != 1 || got[0] != "plan_succeeded/criteria_met" {
		t.Errorf("通知：%v", got)
	}
	if a := h.activity.list[0]; a.IncidentID != "inc-1" || a.Plan.ID != p.ID || a.Plan.Title != "调大内存" || a.Plan.Target == "" || a.Actor != actorSystem {
		t.Errorf("通知的内容：%+v %+v", a, a.Plan)
	}
}

func TestPlan_NotMetRollsBack(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.snaps.mu.Lock()
	h.snaps.snap = deploySnap(1, "1Gi") // 只有一个副本可用
	h.snaps.mu.Unlock()
	h.clock = h.clock.Add(11 * time.Minute)
	tickAndSettle(h.svc)
	p, _ = h.svc.Get(context.Background(), p.ID)
	if p.Status != model.PlanRolledBack {
		t.Fatalf("没达标要改回去：%+v", p)
	}
	last := h.cmds.reqs[len(h.cmds.reqs)-1]
	if limits, _ := last.Params["limits"].(map[string]any); last.Action != command.ActionSetResources || limits["memory"] != "512Mi" {
		t.Errorf("改回去的指令：%+v", last.Params)
	}
	if got := h.activity.kinds(); strings.Join(got, ",") != "plan_rolled_back/" {
		t.Errorf("通知：%v", got)
	}
}

func TestPlan_CommandFailedAndKeepAndRestart(t *testing.T) {
	h := newHarness(t)
	h.cmds.fail = true
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	if p.Status != model.PlanFailed || p.Steps[len(p.Steps)-1].Code != model.PlanCodeCommandFailed {
		t.Errorf("指令失败：%+v", p)
	}
	if _, err := h.svc.Approve(context.Background(), p.ID, model.PlanActor{Name: "alice"}); !errors.Is(err, model.ErrPlanState) {
		t.Errorf("失败的方案不能再批准：%v", err)
	}

	k := h.propose(t, memChange("2Gi"))
	if kept, err := h.svc.Keep(context.Background(), k.ID, "bob"); err != nil || kept.Status != model.PlanKept {
		t.Errorf("只要方案：%+v %v", kept, err)
	}

	// 重启：只能观察（不能改回去）的重启方案，没达标记失败
	h.cmds.fail = false
	r := h.approveAndWait(t, h.propose(t, &model.PlanChange{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}}).ID)
	if r.Reversible || r.Before != nil {
		t.Errorf("重启不能改回去：%+v", r)
	}
	h.snaps.mu.Lock()
	h.snaps.snap = deploySnap(0, "512Mi")
	h.snaps.mu.Unlock()
	h.clock = h.clock.Add(11 * time.Minute)
	tickAndSettle(h.svc)
	if r, _ = h.svc.Get(context.Background(), r.ID); r.Status != model.PlanFailed {
		t.Errorf("重启没达标：%s", r.Status)
	}
	// 只要方案的那个不通知
	if got := h.activity.kinds(); strings.Join(got, ",") != "plan_failed/command_failed,plan_failed/criteria_not_met" {
		t.Errorf("通知：%v", got)
	}
}

func TestBeforeOf(t *testing.T) {
	snap := deploySnap(2, "512Mi")
	if b := beforeOf(snap, model.PlanChange{Kind: model.ChangeSetResources, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}, Container: "postgres", Requests: map[string]string{"cpu": "1"}}); b != nil {
		t.Errorf("原来没有 cpu requests，改回去没法删掉它：%+v", b)
	}
	three := int32(3)
	if b := beforeOf(snap, model.PlanChange{Kind: model.ChangeScale, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}, Replicas: &three}); b == nil || *b.Replicas != 2 {
		t.Errorf("副本数的原值：%+v", b)
	}
	if b := beforeOf(snap, model.PlanChange{Kind: model.ChangeUpdateImage, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}, Container: "postgres", Image: "postgres:17"}); b == nil || b.Image != "postgres:16" {
		t.Errorf("镜像的原值：%+v", b)
	}
	if b := beforeOf(snap, *memChange("1Gi")); b == nil || b.Limits["memory"] != "512Mi" {
		t.Errorf("内存上限的原值：%+v", b)
	}
}

func TestPlan_Level1DoesNotPropose(t *testing.T) {
	h := newHarness(t)
	h.policy.p = PlanPolicy{}
	if err := h.svc.ProposeFromReport(context.Background(), "c1", "inc-1", 7, []model.InvestigationProposal{{Title: "调大内存", Change: memChange("1Gi")}}); err != nil {
		t.Fatal(err)
	}
	if list, _ := plansIn(h.svc, context.Background(), "c1", "inc-1"); len(list) != 0 {
		t.Errorf("1 档不建方案，实际 %d 条", len(list))
	}
}

func TestPlan_Level3AllowlistedRunsWithoutApproval(t *testing.T) {
	h := newHarness(t)
	h.autoReady(PlanPolicy{Propose: true, AutoExecute: true, MaxAutoPerReport: 1, Allowlist: []model.AutonomyRule{
		{Change: model.ChangeScale, TargetKinds: []string{"Deployment"}, Namespaces: []string{"data"}},
	}})
	p := h.propose(t, scaleChange(3))
	h.svc.wg.Wait()
	got, _ := h.svc.Get(context.Background(), p.ID)
	if got.Status != model.PlanWatching || got.ApprovedBy != actorSystem {
		t.Fatalf("白名单里的方案应不等批准直接执行：%+v", got)
	}
	if len(h.audit.logs) != 1 || h.audit.logs[0].Source != command.SourceAI || !h.audit.logs[0].Success || h.audit.logs[0].Path != "/api/v2/plans/"+p.ID {
		t.Errorf("自己执行要记一条来源为 ai 的审计：%+v", h.audit.logs)
	}
	if got := h.activity.kinds(); strings.Join(got, ",") != "plan_auto_executed/" || h.activity.list[0].Actor != actorSystem {
		t.Errorf("自己执行要通知：%v", got)
	}
	// 指令历史记来源 ai，审计带上这条指令：两边对得上；下发通道仍是 web（写操作只开放给 web）
	if len(h.cmds.reqs) != 1 || h.cmds.reqs[0].HistorySource != command.SourceAI || h.cmds.reqs[0].Source != command.SourceWeb {
		t.Errorf("自己执行的指令：历史来源 ai、通道 web：%+v", h.cmds.reqs)
	}
	if h.audit.logs[0].CommandID == "" || h.audit.logs[0].CommandID != h.cmds.reqs[0].CommandID {
		t.Errorf("审计要带上自己执行的那条指令：%q vs %+v", h.audit.logs[0].CommandID, h.cmds.reqs)
	}
}

// 人批准的方案：指令历史照旧记 web（批准的人在指令与审计里）；它没达标时自动改回去也记 web
func TestPlan_HumanApprovedKeepsWebHistory(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, scaleChange(3)).ID)
	if p.Status != model.PlanWatching || len(h.cmds.reqs) != 1 || h.cmds.reqs[0].HistorySource != "" {
		t.Errorf("人批准的：历史来源跟通道走（空 = web）：%+v %+v", p, h.cmds.reqs)
	}
}

func TestPlan_Level3OutsideAllowlistWaits(t *testing.T) {
	h := newHarness(t)
	h.policy.p = PlanPolicy{Propose: true, AutoExecute: true, Allowlist: []model.AutonomyRule{
		{Change: model.ChangeSetResources, TargetKinds: []string{"Deployment"}, Namespaces: []string{"web"}},
	}}
	p := h.propose(t, memChange("1Gi"))
	if p.Status != model.PlanProposed || len(h.cmds.reqs) != 0 || len(h.audit.logs) != 0 {
		t.Errorf("白名单外的照 2 档等批准：%+v，指令 %d，审计 %d", p, len(h.cmds.reqs), len(h.audit.logs))
	}
}

func TestPlan_Level3BusyTargetStaysProposed(t *testing.T) {
	h := newHarness(t)
	first := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID) // 同一对象已在观察
	if first.Status != model.PlanWatching {
		t.Fatalf("前一个方案应在观察：%s", first.Status)
	}
	h.autoReady(PlanPolicy{Propose: true, AutoExecute: true, MaxAutoPerReport: 1, Allowlist: []model.AutonomyRule{
		{Change: model.ChangeScale, TargetKinds: []string{"Deployment"}},
	}})
	p := h.propose(t, scaleChange(3))
	if p.Status != model.PlanProposed || len(h.audit.logs) != 1 || h.audit.logs[0].Success || h.audit.logs[0].StatusCode != 409 {
		t.Errorf("对象正忙：方案留在待批准、审计记失败：%+v %+v", p, h.audit.logs)
	}
	if got := h.activity.kinds(); len(got) != 0 {
		t.Errorf("没执行成不通知：%v", got)
	}
}

// 3 档一份报告最多自己执行 MaxAutoPerReport 条，其余留在待批准
func TestPlan_Level3AtMostOnePerReport(t *testing.T) {
	h := newHarness(t)
	h.autoReady(PlanPolicy{Propose: true, AutoExecute: true, MaxAutoPerReport: 1, Allowlist: []model.AutonomyRule{
		{Change: model.ChangeScale, TargetKinds: []string{"Deployment"}},
		{Change: model.ChangeRestart, TargetKinds: []string{"Deployment"}},
	}})
	other := &model.PlanChange{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "web"}}
	if err := h.svc.ProposeFromReport(context.Background(), "c1", "inc-1", 7, []model.InvestigationProposal{
		{Title: "加副本", Change: scaleChange(3)}, {Title: "重启 web", Change: other},
	}); err != nil {
		t.Fatal(err)
	}
	h.svc.wg.Wait()
	list, _ := plansIn(h.svc, context.Background(), "c1", "inc-1")
	running := 0
	for _, p := range list {
		if p.Status != model.PlanProposed {
			running++
		}
	}
	if running != 1 || len(h.cmds.reqs) != 1 {
		t.Errorf("一份报告只自己执行一条：%d 条不在待批准，指令 %d", running, len(h.cmds.reqs))
	}
}

// 换镜像、改资源不允许进 3 档白名单：库里已有的这类规则也不生效
func TestPlan_Level3IgnoresDisallowedRules(t *testing.T) {
	h := newHarness(t)
	h.autoReady(PlanPolicy{Propose: true, AutoExecute: true, MaxAutoPerReport: 1, Allowlist: []model.AutonomyRule{
		{Change: model.ChangeSetResources, TargetKinds: []string{"Deployment"}},
	}})
	if p := h.propose(t, memChange("1Gi")); p.Status != model.PlanProposed || len(h.cmds.reqs) != 0 {
		t.Errorf("改资源要人批准：%s，指令 %d", p.Status, len(h.cmds.reqs))
	}
}

// 达标、改动保留之后对象又被改回（常见是同步回 git 里的值）：方案卡上要看得出来改动已经不在了
func TestPlan_SucceededThenChangedBack(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.snaps.mu.Lock()
	h.snaps.snap = deploySnap(2, "1Gi")
	h.snaps.mu.Unlock()
	h.clock = h.clock.Add(11 * time.Minute)
	tickAndSettle(h.svc)
	if p, _ = h.svc.Get(context.Background(), p.ID); p.Status != model.PlanSucceeded || p.ChangeGone {
		t.Fatalf("达标且改动还在：%s gone=%v", p.Status, p.ChangeGone)
	}
	h.snaps.mu.Lock()
	h.snaps.snap = deploySnap(2, "512Mi")
	h.snaps.mu.Unlock()
	if p, _ = h.svc.Get(context.Background(), p.ID); !p.ChangeGone {
		t.Errorf("改动被改回了要标出来：%+v", p)
	}
}
