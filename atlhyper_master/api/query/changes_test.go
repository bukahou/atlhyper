package query

import (
	"AtlHyper/atlhyper_master/changes/record"
	"context"
	"slices"
	"sort"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger/loggertest"
)

type fakeChangeEvents struct {
	rows  []database.ChangeEvent
	total int64
	got   database.ChangeEventQuery
	calls int
}

func (f *fakeChangeEvents) InsertBatch(context.Context, []database.ChangeEvent) error { return nil }
func (f *fakeChangeEvents) List(_ context.Context, q database.ChangeEventQuery) ([]database.ChangeEvent, error) {
	f.got, f.calls = q, f.calls+1
	return f.rows, nil
}
func (f *fakeChangeEvents) Count(context.Context, database.ChangeEventQuery) (int64, error) {
	return f.total, nil
}
func (f *fakeChangeEvents) SetReleaseCheck(context.Context, []string, string) error { return nil }
func (f *fakeChangeEvents) DeleteBefore(context.Context, time.Time) (int64, error)  { return 0, nil }
func (f *fakeChangeEvents) AbsorbedCommandIDs(_ context.Context, _ string, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, e := range f.rows {
		for _, id := range ids {
			if e.CommandID != "" && e.CommandID == id {
				out[id] = true
			}
		}
	}
	return out, nil
}
func (f *fakeChangeEvents) LatestByKind(context.Context, string, string) (map[string]time.Time, error) {
	return map[string]time.Time{"shop/deployment/checkout": tq}, nil
}

type fakeCommands struct {
	database.CommandHistoryRepository
	rows  []*database.CommandHistory
	byID  map[string]*database.CommandHistory
	got   database.CommandQueryOpts
	calls int
}

func (f *fakeCommands) GetByCommandID(_ context.Context, id string) (*database.CommandHistory, error) {
	return f.byID[id], nil
}

func (f *fakeCommands) List(_ context.Context, opts database.CommandQueryOpts) ([]*database.CommandHistory, error) {
	f.got, f.calls = opts, f.calls+1
	return f.rows, nil
}
func (f *fakeCommands) Count(context.Context, database.CommandQueryOpts) (int64, error) {
	return int64(len(f.rows)), nil
}

type fakeUsers struct{ calls int }

func (f *fakeUsers) GetByID(_ context.Context, id int64) (*database.User, error) {
	f.calls++
	return &database.User{ID: id, Username: "ops-lead"}, nil
}

var tq = time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)

func changeFixture() (*fakeChangeEvents, *fakeCommands, *fakeUsers) {
	events := &fakeChangeEvents{total: 2, rows: []database.ChangeEvent{
		{ID: "e2", At: tq.Add(3 * time.Minute), Kind: "scale", EntityKey: "shop/deployment/checkout", Detail: `{"replicas":{"from":3,"to":5}}`, Source: "k8s"},
		{ID: "e1", At: tq.Add(1 * time.Minute), Kind: "rollout", EntityKey: "shop/deployment/checkout", Detail: `not json`, Actor: "x", Source: "k8s"},
	}}
	commands := &fakeCommands{rows: []*database.CommandHistory{
		{CommandID: "c-1", UserID: 7, Action: "restart", Status: "success", TargetKind: "Deployment", TargetNamespace: "shop", TargetName: "checkout", CreatedAt: tq.Add(2 * time.Minute)},
		{CommandID: "c-0", UserID: 7, Action: "cordon", Status: "failed", TargetKind: "Node", TargetName: "node-a", CreatedAt: tq},
	}}
	return events, commands, &fakeUsers{}
}

func TestListChanges_MergesBothSourcesNewestFirst(t *testing.T) {
	events, commands, users := changeFixture()
	q := NewChangeQuery(events, commands, users)
	got, err := q.ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", From: tq.Add(-time.Hour), To: tq.Add(time.Hour), Limit: 10, WithActor: true})
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, it := range got.Items {
		ids = append(ids, it.ID)
	}
	if want := "e2 cmd:c-1 e1 cmd:c-0"; joinIDs(ids) != want {
		t.Fatalf("顺序 %v，want %s", ids, want)
	}
	if got.Total != 4 {
		t.Errorf("total %d", got.Total)
	}
	cmd := got.Items[1]
	if cmd.Kind != "command" || cmd.Source != "atlhyper" || cmd.Actor != "ops-lead" || cmd.Entity.Key != "shop/deployment/checkout" || cmd.Entity.Kind != "deployment" {
		t.Errorf("指令那一条 %+v", cmd)
	}
	if string(cmd.Detail) != `{"action":"restart","commandId":"c-1","status":"success"}` {
		t.Errorf("指令 detail %s", cmd.Detail)
	}
	if node := got.Items[3]; node.Entity.Key != "_cluster/node/node-a" || node.Entity.Namespace != "" {
		t.Errorf("节点实体 %+v", node.Entity)
	}
	if string(got.Items[2].Detail) != "{}" {
		t.Errorf("坏的 detail 应退回 {}：%s", got.Items[2].Detail)
	}
	if users.calls != 1 {
		t.Errorf("同一个操作人只查一次：%d", users.calls)
	}
	if len(commands.got.Actions) == 0 || commands.got.Since != tq.Add(-time.Hour) {
		t.Errorf("指令只取写动作、带时间窗：%+v", commands.got)
	}
}

func TestListChanges_HidesActorWithoutPermission(t *testing.T) {
	events, commands, users := changeFixture()
	got, _ := NewChangeQuery(events, commands, users).ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", From: tq.Add(-time.Hour), To: tq.Add(time.Hour), Limit: 10})
	for _, it := range got.Items {
		if it.Actor != "" {
			t.Errorf("无权看操作人时应为空：%+v", it)
		}
	}
	if users.calls != 0 {
		t.Errorf("不该去查用户：%d", users.calls)
	}
}

func TestListChanges_LimitAndKinds(t *testing.T) {
	events, commands, users := changeFixture()
	q := NewChangeQuery(events, commands, users)
	got, _ := q.ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", From: tq, To: tq.Add(time.Hour), Limit: 2})
	if len(got.Items) != 2 || got.Items[0].ID != "e2" || got.Total != 4 {
		t.Errorf("截到 limit、total 不截：%+v", got)
	}

	events.calls, commands.calls = 0, 0
	_, _ = q.ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", From: tq, To: tq.Add(time.Hour), Limit: 5, Kinds: []string{"command"}})
	if events.calls != 0 || commands.calls != 1 {
		t.Errorf("只要指令时不读变更表：events %d commands %d", events.calls, commands.calls)
	}

	events.calls, commands.calls = 0, 0
	_, _ = q.ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", From: tq, To: tq.Add(time.Hour), Limit: 5, Kinds: []string{"rollout"}, EntityKey: "shop/deployment/checkout"})
	if events.calls != 1 || commands.calls != 0 || len(events.got.Kinds) != 1 || events.got.EntityKey != "shop/deployment/checkout" {
		t.Errorf("不要指令时不读指令历史：%+v", events.got)
	}

	_, _ = q.ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", From: tq, To: tq.Add(time.Hour), Limit: 5, EntityKey: "_cluster/node/node-a"})
	if commands.got.TargetKind != "node" || commands.got.TargetName != "node-a" || commands.got.TargetNamespace != "" {
		t.Errorf("按实体筛指令：%+v", commands.got)
	}
}

func joinIDs(ids []string) string {
	out := ""
	for i, id := range ids {
		if i > 0 {
			out += " "
		}
		out += id
	}
	return out
}

// fakePlans 按 SQL 的语义筛步骤（集群、对象、状态、左闭右开的时间窗，新的在前）
type fakePlans struct {
	plans []*database.ActionPlan
	steps map[string][]database.ActionPlanStep
	got   database.ActionPlanStepQuery
}

func (f *fakePlans) StepsBetween(_ context.Context, q database.ActionPlanStepQuery) ([]database.ActionPlanStepRow, int64, error) {
	f.got = q
	out := []database.ActionPlanStepRow{}
	for _, p := range f.plans {
		if p.ClusterID != q.ClusterID || (q.TargetKey != "" && p.TargetKey != q.TargetKey) {
			continue
		}
		for _, st := range f.steps[p.ID] {
			if !slices.Contains(q.Statuses, st.Status) || st.At.Before(q.Since) || !st.At.Before(q.Until) {
				continue
			}
			st.PlanID = p.ID
			out = append(out, database.ActionPlanStepRow{ActionPlanStep: st, TargetKey: p.TargetKey, ChangeJSON: p.ChangeJSON, ApprovedBy: p.ApprovedBy})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out, int64(len(out)), nil
}

func (f *fakePlans) PlanCommandIDs(_ context.Context, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, steps := range f.steps {
		for _, st := range steps {
			if st.CommandID != "" && slices.Contains(ids, st.CommandID) {
				out[st.CommandID] = true
			}
		}
	}
	return out, nil
}

// 方案进入观察记一条「方案执行」，改回去记一条「方案已改回」；它下发的指令不再另记一条
func TestListChanges_PlanSteps(t *testing.T) {
	events, commands, users := changeFixture()
	commands.rows = append(commands.rows, &database.CommandHistory{CommandID: "plan-cmd", UserID: 7, Action: "scale", Status: "success",
		TargetKind: "Deployment", TargetNamespace: "shop", TargetName: "checkout", CreatedAt: tq.Add(4 * time.Minute)})
	plans := &fakePlans{
		plans: []*database.ActionPlan{{ID: "plan-1", ClusterID: "c1", Status: "rolled_back", TargetKey: "shop/deployment/checkout", ChangeJSON: `{"kind":"scale"}`, ApprovedBy: "alice"}},
		steps: map[string][]database.ActionPlanStep{"plan-1": {
			{Status: "executing", At: tq.Add(4 * time.Minute), Actor: "alice", CommandID: "plan-cmd"},
			{Status: "watching", At: tq.Add(4 * time.Minute), Actor: "atlhyper", CommandID: "plan-cmd"},
			{Status: "rolling_back", At: tq.Add(14 * time.Minute), Actor: "atlhyper"},
			{Status: "rolled_back", At: tq.Add(15 * time.Minute), Actor: "atlhyper", CommandID: "rb-cmd"},
		}},
	}
	q := NewChangeQuery(events, commands, users)
	q.plans = plans
	got, err := q.ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", From: tq.Add(-time.Hour), To: tq.Add(time.Hour), Limit: 20, WithActor: true})
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, it := range got.Items {
		kinds = append(kinds, it.Kind+"/"+it.ID)
		if it.ID == "cmd:plan-cmd" {
			t.Errorf("方案下发的指令不再另记：%+v", it)
		}
	}
	first := got.Items[0]
	if first.Kind != record.KindPlanRolledBack || first.Entity.Key != "shop/deployment/checkout" {
		t.Errorf("最新的是改回去：%v", kinds)
	}
	var executed *model.ChangeItem
	for i := range got.Items {
		if got.Items[i].Kind == record.KindPlanExecuted {
			executed = &got.Items[i]
		}
	}
	if executed == nil || executed.Actor != "alice" || string(executed.Detail) != `{"change":"scale","planId":"plan-1"}` {
		t.Errorf("方案执行：%+v", executed)
	}
}

// 种类只筛一种方案变更时，只返回这一种
func TestListChanges_PlanKindsFilter(t *testing.T) {
	events, commands, users := changeFixture()
	plans := &fakePlans{
		plans: []*database.ActionPlan{{ID: "plan-1", ClusterID: "c1", Status: "rolled_back", TargetKey: "shop/deployment/checkout", ChangeJSON: `{"kind":"scale"}`, ApprovedBy: "alice"}},
		steps: map[string][]database.ActionPlanStep{"plan-1": {
			{Status: "executing", At: tq.Add(4 * time.Minute), Actor: "alice", CommandID: "plan-cmd"},
			{Status: "watching", At: tq.Add(4 * time.Minute), Actor: "atlhyper", CommandID: "plan-cmd"},
			{Status: "rolled_back", At: tq.Add(15 * time.Minute), Actor: "atlhyper", CommandID: "rb-cmd"},
		}},
	}
	q := NewChangeQuery(events, commands, users)
	q.plans = plans
	for kind, want := range map[string]string{record.KindPlanExecuted: "plan:plan-1:executed", record.KindPlanRolledBack: "plan:plan-1:rolled_back"} {
		got, err := q.ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", From: tq.Add(-time.Hour), To: tq.Add(time.Hour), Limit: 20, Kinds: []string{kind}})
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, it := range got.Items {
			ids = append(ids, it.ID)
		}
		if len(ids) != 1 || ids[0] != want || got.Total != 1 {
			t.Errorf("只筛 %s：%v total %d", kind, ids, got.Total)
		}
	}
}

// 「方案执行」按执行完成那一步记时间：滚动完成那一步（状态也是观察中）不算
func TestListChanges_PlanExecutedSkipsRolloutDone(t *testing.T) {
	events, commands, users := changeFixture()
	plans := &fakePlans{
		plans: []*database.ActionPlan{{ID: "plan-1", ClusterID: "c1", Status: "watching", TargetKey: "shop/deployment/checkout", ChangeJSON: `{"kind":"scale"}`, ApprovedBy: "alice"}},
		steps: map[string][]database.ActionPlanStep{"plan-1": {
			{Status: "executing", At: tq.Add(4 * time.Minute), Actor: "alice", CommandID: "plan-cmd"},
			{Status: "watching", At: tq.Add(5 * time.Minute), Actor: "atlhyper", CommandID: "plan-cmd"},
			{Status: "watching", At: tq.Add(7 * time.Minute), Actor: "atlhyper", Code: model.PlanCodeRolloutDone},
			{Status: "watching", At: tq.Add(6 * time.Minute), Actor: "atlhyper", Code: model.PlanCodeControllerCaughtUp},
			{Status: "watching", At: tq.Add(6 * time.Minute), Actor: "atlhyper", Code: model.PlanCodeAwaitingController},
		}},
	}
	q := NewChangeQuery(events, commands, users)
	q.plans = plans
	got, err := q.ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", From: tq.Add(-time.Hour), To: tq.Add(time.Hour), Limit: 20, Kinds: []string{record.KindPlanExecuted}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].At != database.Stamp(tq.Add(5*time.Minute)) {
		t.Errorf("方案执行记在执行完成那一刻：%+v", got.Items)
	}
}

// 改回之后接着看恢复没有的那几步（状态也是已改回）不当成又改回了一次，条数也不多算
func TestListChanges_RolledBackOnce(t *testing.T) {
	events, commands, users := changeFixture()
	plans := &fakePlans{
		plans: []*database.ActionPlan{{ID: "plan-1", ClusterID: "c1", Status: "rolled_back", TargetKey: "shop/deployment/checkout", ChangeJSON: `{"kind":"scale"}`, ApprovedBy: "alice"}},
		steps: map[string][]database.ActionPlanStep{"plan-1": {
			{Status: "rolled_back", At: tq.Add(5 * time.Minute), Actor: "atlhyper", CommandID: "back-cmd"},
			{Status: "rolled_back", At: tq.Add(6 * time.Minute), Actor: "atlhyper", Code: model.PlanCodeRolloutDone},
			{Status: "rolled_back", At: tq.Add(16 * time.Minute), Actor: "atlhyper", Code: model.PlanCodeRollbackNotRecovered},
		}},
	}
	q := NewChangeQuery(events, commands, users)
	q.plans = plans
	got, err := q.ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", From: tq.Add(-time.Hour), To: tq.Add(time.Hour), Limit: 20, Kinds: []string{record.KindPlanRolledBack}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].At != database.Stamp(tq.Add(5*time.Minute)) || got.Total != 1 {
		t.Errorf("改回记在改回去完成那一刻、只一条：%d %+v", got.Total, got.Items)
	}
}

// 方案存着的改动读不出来：这一行照给，日志里写明是哪一个方案
func TestListChanges_PlanChangeUnreadable(t *testing.T) {
	logs, _ := loggertest.CaptureExport(t)
	events, commands, users := changeFixture()
	q := NewChangeQuery(events, commands, users)
	q.plans = &fakePlans{
		plans: []*database.ActionPlan{{ID: "plan-1", ClusterID: "c1", Status: "watching", TargetKey: "shop/deployment/checkout", ChangeJSON: `{"kind":`, ApprovedBy: "alice"}},
		steps: map[string][]database.ActionPlanStep{"plan-1": {{Status: "watching", At: tq.Add(5 * time.Minute), Actor: "atlhyper", CommandID: "plan-cmd"}}},
	}
	got, err := q.ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", From: tq.Add(-time.Hour), To: tq.Add(time.Hour), Limit: 20, Kinds: []string{record.KindPlanExecuted}})
	if err != nil || len(got.Items) != 1 {
		t.Fatalf("这一行照给：%+v %v", got, err)
	}
	if said := logs.Records(); len(said) != 1 || said[0].Attrs["plan"] != "plan-1" {
		t.Errorf("要留下是哪一个方案：%+v", said)
	}
}
