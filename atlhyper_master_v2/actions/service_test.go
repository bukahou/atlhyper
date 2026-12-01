package actions

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

type fakeCmds struct {
	mu   sync.Mutex
	reqs []*model.CreateCommandRequest
	fail bool
}

func (f *fakeCmds) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, req)
	if f.fail {
		return &command.Result{CommandID: "cmd-x", Success: false, Error: "boom"}, nil
	}
	return &command.Result{CommandID: "cmd-" + req.Action, Success: true}, nil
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

func dbForTest(t *testing.T) *database.DB {
	t.Helper()
	db, err := database.NewDatabase(database.Config{Type: "sqlite", Path: filepath.Join(t.TempDir(), "t.db")}, sqlite.NewDialect())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Conn.Close() })
	repo.Init(db, sqlite.NewDialect())
	return db
}

func deploySnap(available int32, memLimit string) *cluster.ClusterSnapshot {
	replicas := int32(2)
	return &cluster.ClusterSnapshot{Deployments: []cluster.Deployment{{
		Summary:  cluster.DeploymentSummary{Name: "db", Namespace: "data", Replicas: replicas, Available: available},
		Spec:     cluster.DeploymentSpec{Replicas: &replicas},
		Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "postgres", Image: "postgres:16", Limits: map[string]string{"memory": memLimit}}}},
	}}}
}

func memChange(limit string) *model.PlanChange {
	return &model.PlanChange{Kind: model.ChangeSetResources, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}, Container: "postgres", Limits: map[string]string{"memory": limit}}
}

type harness struct {
	svc   *PlanService
	cmds  *fakeCmds
	snaps *fakeSnaps
	clock time.Time
}

func newHarness(t *testing.T) *harness {
	db := dbForTest(t)
	h := &harness{cmds: &fakeCmds{}, snaps: &fakeSnaps{snap: deploySnap(2, "512Mi")}, clock: time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)}
	h.svc = NewPlanService(db.ActionPlans, h.cmds, h.snaps)
	h.svc.now = func() time.Time { return h.clock }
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
	list, err := h.svc.List(ctx, "c1", "inc-1")
	if err != nil || len(list) == 0 {
		t.Fatalf("建方案：%v %v", list, err)
	}
	return list[0]
}

func (h *harness) approveAndWait(t *testing.T, id string) *model.ActionPlan {
	t.Helper()
	if _, err := h.svc.Approve(context.Background(), id, "alice"); err != nil {
		t.Fatal(err)
	}
	h.svc.wg.Wait() // 等后台执行
	p, _ := h.svc.Get(context.Background(), id)
	return p
}

func TestPlan_ProposeOnlyValidChanges(t *testing.T) {
	h := newHarness(t)
	p := h.propose(t, memChange("1Gi"))
	list, _ := h.svc.List(context.Background(), "c1", "inc-1")
	if len(list) != 1 || p.Status != model.PlanProposed || p.Source != "investigation" || p.ReportID != 7 || len(p.Criteria) != 2 || p.WatchSeconds != 600 || !p.Reversible {
		t.Errorf("只建合格的那一条：%d 条，%+v", len(list), p)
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
	if _, err := h.svc.Approve(context.Background(), other.ID, "bob"); !errors.Is(err, model.ErrPlanTargetBusy) {
		t.Errorf("同一对象互斥：%v", err)
	}
	// 观察期没到不判
	h.clock = h.clock.Add(5 * time.Minute)
	h.svc.tick()
	if p, _ := h.svc.Get(context.Background(), p.ID); p.Status != model.PlanWatching {
		t.Errorf("观察期没到：%s", p.Status)
	}
	h.clock = h.clock.Add(6 * time.Minute)
	h.svc.tick()
	p, _ = h.svc.Get(context.Background(), p.ID)
	if p.Status != model.PlanSucceeded || p.Steps[len(p.Steps)-1].Code != CodeCriteriaMet {
		t.Errorf("达标：%+v", p)
	}
}

func TestPlan_NotMetRollsBack(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.snaps.mu.Lock()
	h.snaps.snap = deploySnap(1, "1Gi") // 只有一个副本可用
	h.snaps.mu.Unlock()
	h.clock = h.clock.Add(11 * time.Minute)
	h.svc.tick()
	p, _ = h.svc.Get(context.Background(), p.ID)
	if p.Status != model.PlanRolledBack {
		t.Fatalf("没达标要改回去：%+v", p)
	}
	last := h.cmds.reqs[len(h.cmds.reqs)-1]
	if limits, _ := last.Params["limits"].(map[string]any); last.Action != command.ActionSetResources || limits["memory"] != "512Mi" {
		t.Errorf("改回去的指令：%+v", last.Params)
	}
}

func TestPlan_CommandFailedAndKeepAndRestart(t *testing.T) {
	h := newHarness(t)
	h.cmds.fail = true
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	if p.Status != model.PlanFailed || p.Steps[len(p.Steps)-1].Code != CodeCommandFailed {
		t.Errorf("指令失败：%+v", p)
	}
	if _, err := h.svc.Approve(context.Background(), p.ID, "alice"); !errors.Is(err, model.ErrPlanState) {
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
	h.svc.tick()
	if r, _ = h.svc.Get(context.Background(), r.ID); r.Status != model.PlanFailed {
		t.Errorf("重启没达标：%s", r.Status)
	}
}

func TestPlan_ResumeAfterRestart(t *testing.T) {
	h := newHarness(t)
	p := h.propose(t, memChange("1Gi"))
	// 模拟批准后、指令还没回来时 Master 重启：状态停在 executing
	row, _ := h.svc.repo.Get(context.Background(), p.ID)
	row.Status, row.UpdatedAt = model.PlanExecuting, h.clock
	if ok, err := h.svc.repo.Transition(context.Background(), row, model.PlanProposed, database.ActionPlanStep{At: h.clock, Status: model.PlanExecuting, Actor: "alice"}); !ok || err != nil {
		t.Fatal(err)
	}
	h.svc.resume()
	if p, _ = h.svc.Get(context.Background(), p.ID); p.Status != model.PlanWatching || p.Steps[len(p.Steps)-1].Code != CodeResumed {
		t.Errorf("重启后接着观察：%+v", p)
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
