package actions

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// targetSnap data 命名空间里：Deployment db（容器 postgres、exporter）、Deployment cache、StatefulSet queue；别的命名空间里的 Deployment web
func targetSnap() *cluster.ClusterSnapshot {
	snap := deploySnap(2, "512Mi")
	snap.Deployments[0].Template.Containers = append(snap.Deployments[0].Template.Containers, cluster.ContainerDetail{Name: "exporter", Image: "exporter:1"})
	snap.Deployments = append(snap.Deployments,
		cluster.Deployment{Summary: cluster.DeploymentSummary{Name: "cache", Namespace: "data"}},
		cluster.Deployment{Summary: cluster.DeploymentSummary{Name: "web", Namespace: "front"}})
	snap.StatefulSets = []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Name: "queue", Namespace: "data"},
		Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "rabbit"}}}}}
	return snap
}

func target(kind, name string) model.PlanTarget {
	return model.PlanTarget{Kind: kind, Namespace: "data", Name: name}
}

// 交报告时拿快照核对改动的对象与容器：不在时说清实际有什么；没有快照、这一类没采到时不核对
func TestTargetInSnapshot(t *testing.T) {
	stale := func(kind string, unavailable bool) *cluster.ClusterSnapshot {
		s := targetSnap()
		s.StaleKinds = []cluster.StaleKind{{Kind: kind, Unavailable: unavailable}}
		return s
	}
	for _, c := range []struct {
		name   string
		snap   *cluster.ClusterSnapshot
		change model.PlanChange
		want   model.ChangeTargetCheck
	}{
		{"名字都对：改资源", targetSnap(), *memChange("1Gi"),
			model.ChangeTargetCheck{Containers: []string{"postgres", "exporter"}}},
		{"名字都对：换镜像第二个容器", targetSnap(), model.PlanChange{Kind: model.ChangeUpdateImage, Target: target("Deployment", "db"), Container: "exporter", Image: "exporter:2"},
			model.ChangeTargetCheck{Containers: []string{"postgres", "exporter"}}},
		{"容器写错（合法的名字）", targetSnap(), model.PlanChange{Kind: model.ChangeSetResources, Target: target("Deployment", "db"), Container: "main", Limits: map[string]string{"memory": "1Gi"}},
			model.ChangeTargetCheck{ContainerMissing: true, Containers: []string{"postgres", "exporter"}}},
		{"回到上一次的镜像也核对容器", targetSnap(), model.PlanChange{Kind: model.ChangeRollbackImage, Target: target("Deployment", "db"), Container: "main"},
			model.ChangeTargetCheck{ContainerMissing: true, Containers: []string{"postgres", "exporter"}}},
		{"调副本数不看容器", targetSnap(), *scaleChange(3),
			model.ChangeTargetCheck{Containers: []string{"postgres", "exporter"}}},
		{"重启不看容器", targetSnap(), model.PlanChange{Kind: model.ChangeRestart, Target: target("StatefulSet", "queue"), Container: "main"},
			model.ChangeTargetCheck{Containers: []string{"rabbit"}}},
		{"对象不在：列出这个命名空间里同类的", targetSnap(), model.PlanChange{Kind: model.ChangeRestart, Target: target("Deployment", "dbb")},
			model.ChangeTargetCheck{TargetMissing: true, Siblings: []string{"cache", "db"}}},
		{"对象不在：同名的是别的类型", targetSnap(), model.PlanChange{Kind: model.ChangeRestart, Target: target("Deployment", "queue")},
			model.ChangeTargetCheck{TargetMissing: true, SameNameKinds: []string{"StatefulSet"}, Siblings: []string{"cache", "db"}}},
		{"对象不在：这个命名空间里没有这一类", targetSnap(), model.PlanChange{Kind: model.ChangeRestart, Target: target("DaemonSet", "agent")},
			model.ChangeTargetCheck{TargetMissing: true}},
		{"这个集群还没有快照：不核对", nil, *memChange("1Gi"),
			model.ChangeTargetCheck{Skipped: model.TargetCheckNoSnapshot}},
		{"这一类这一轮没采到、沿用上一轮：不核对", stale(cluster.StaleKindDeployments, false), model.PlanChange{Kind: model.ChangeRestart, Target: target("Deployment", "new-one")},
			model.ChangeTargetCheck{Skipped: model.TargetCheckNotCollected}},
		{"这一类这一轮没采到、留空：不核对", stale(cluster.StaleKindDeployments, true), model.PlanChange{Kind: model.ChangeSetResources, Target: target("Deployment", "db"), Container: "main"},
			model.ChangeTargetCheck{Skipped: model.TargetCheckNotCollected}},
		{"别的类没采到：照常核对", stale(cluster.StaleKindStatefulSets, true), model.PlanChange{Kind: model.ChangeSetResources, Target: target("Deployment", "db"), Container: "main"},
			model.ChangeTargetCheck{ContainerMissing: true, Containers: []string{"postgres", "exporter"}}},
	} {
		got := TargetInSnapshot(c.snap, c.change)
		if got.Skipped != c.want.Skipped || got.TargetMissing != c.want.TargetMissing || got.ContainerMissing != c.want.ContainerMissing ||
			!slices.Equal(got.Containers, c.want.Containers) || !slices.Equal(got.Siblings, c.want.Siblings) || !slices.Equal(got.SameNameKinds, c.want.SameNameKinds) {
			t.Errorf("%s：%+v，要 %+v", c.name, got, c.want)
		}
		if got.Missing() != (c.want.TargetMissing || c.want.ContainerMissing) {
			t.Errorf("%s：Missing() = %v", c.name, got.Missing())
		}
	}
}

type failingSnaps struct{}

func (failingSnaps) GetSnapshot(string) (*cluster.ClusterSnapshot, error) {
	return nil, errors.New("boom")
}

// 方案服务按集群取最新快照核对；快照读不到时返回错误（调用方照旧放行）
func TestPlanService_CheckTarget(t *testing.T) {
	h := newHarness(t)
	got, err := h.svc.CheckTarget("c1", model.PlanChange{Kind: model.ChangeSetResources, Target: target("Deployment", "db"), Container: "main"})
	if err != nil || !got.ContainerMissing || !slices.Equal(got.Containers, []string{"postgres"}) {
		t.Errorf("读最新快照核对：%+v %v", got, err)
	}
	h.snaps.snap = nil
	if got, err := h.svc.CheckTarget("c1", *memChange("1Gi")); err != nil || got.Skipped != model.TargetCheckNoSnapshot || got.Missing() {
		t.Errorf("还没有快照：%+v %v", got, err)
	}
	h.svc.snaps = failingSnaps{}
	if got, err := h.svc.CheckTarget("c1", *memChange("1Gi")); err == nil || got.Missing() {
		t.Errorf("读不到快照要报错、不当成不在：%+v %v", got, err)
	}
}

// 回到上一次的镜像：对象与容器都在时再看能不能定出镜像（与建方案同一套规则）—— 只能回滚第一个容器、名下要有别的镜像；
// ReplicaSet 这一轮没采到时不判有没有别的镜像（列表是沿用的或空的）
func TestTargetInSnapshot_Rollback(t *testing.T) {
	withHistory := func(images ...string) *cluster.ClusterSnapshot {
		s := targetSnap()
		for i, img := range images {
			s.ReplicaSets = append(s.ReplicaSets, rs(fmt.Sprintf("db-%d", i+1), strconv.Itoa(i+1), img))
		}
		return s
	}
	rsStale := func(images ...string) *cluster.ClusterSnapshot {
		s := withHistory(images...)
		s.StaleKinds = []cluster.StaleKind{{Kind: cluster.StaleKindReplicaSets, Unavailable: true}}
		return s
	}
	back := func(container string) model.PlanChange {
		c := *rollback()
		c.Container = container
		return c
	}
	for _, c := range []struct {
		name              string
		snap              *cluster.ClusterSnapshot
		change            model.PlanChange
		rollback, current string
		containerMissing  bool
	}{
		{"第一个容器、历史里有别的镜像：定得出", withHistory("postgres:15", "postgres:16"), back("postgres"), "", "", false},
		{"第二个容器：只能回滚第一个", withHistory("postgres:15", "postgres:16"), back("exporter"), model.TargetRollbackNotFirst, "", false},
		{"历史里只有现在的镜像", withHistory("postgres:16"), back("postgres"), model.TargetRollbackNoHistory, "postgres:16", false},
		{"没有历史", targetSnap(), back("postgres"), model.TargetRollbackNoHistory, "postgres:16", false},
		{"ReplicaSet 没采到：不判有没有别的镜像", rsStale(), back("postgres"), "", "", false},
		{"ReplicaSet 没采到也只能回滚第一个容器", rsStale(), back("exporter"), model.TargetRollbackNotFirst, "", false},
		{"容器不在：只说容器不在", withHistory("postgres:15", "postgres:16"), back("main"), "", "", true},
		{"不是回滚：不判", withHistory(), *memChange("1Gi"), "", "", false},
	} {
		got := TargetInSnapshot(c.snap, c.change)
		if got.Rollback != c.rollback || got.CurrentImage != c.current || got.ContainerMissing != c.containerMissing || got.TargetMissing || got.Skipped != "" {
			t.Errorf("%s：%+v", c.name, got)
		}
		if got.Missing() != c.containerMissing {
			t.Errorf("%s：定不出镜像不算对象或容器不在（批准时只看对象与容器）：Missing() = %v", c.name, got.Missing())
		}
	}
}

// 批准时再按最新快照核对一次对象与容器：不在时拒绝（ErrPlanTargetMissing），方案留在待批准、不下发；
// 没有快照、这一类这一轮没采到时照旧执行，并在日志里记下没核对的原因
func TestPlan_ApproveChecksTarget(t *testing.T) {
	buf := captureLogs(t)
	ctx := context.Background()
	alice := model.PlanActor{Name: "alice"}
	refused := func(name string, h *harness, id string) {
		t.Helper()
		if _, err := h.svc.Approve(ctx, id, alice); !errors.Is(err, model.ErrPlanTargetMissing) {
			t.Errorf("%s：批准要拒绝：%v", name, err)
		}
		if got := h.get(t, id); got.Status != model.PlanProposed || len(got.Steps) != 1 || len(h.cmds.reqs) != 0 {
			t.Errorf("%s：拒绝后仍是待批准、没下发：%s %d 步 %d 条指令", name, got.Status, len(got.Steps), len(h.cmds.reqs))
		}
	}

	// 容器不是这个对象的容器
	h := newHarness(t)
	refused("容器不在", h, h.propose(t, &model.PlanChange{Kind: model.ChangeSetResources, Target: target("Deployment", "db"), Container: "sidecar", Limits: map[string]string{"memory": "1Gi"}}).ID)
	// 建方案之后对象没了
	h2 := newHarness(t)
	p2 := h2.propose(t, memChange("1Gi"))
	h2.setSnap(targetSnap())
	h2.snaps.snap.Deployments = h2.snaps.snap.Deployments[1:]
	refused("对象不在", h2, p2.ID)
	// 重启、调副本数只看对象
	h3 := newHarness(t)
	p3 := h3.propose(t, &model.PlanChange{Kind: model.ChangeRestart, Target: target("Deployment", "gone")})
	refused("重启的对象不在", h3, p3.ID)

	// 这一类这一轮没采到（留空）、还没有快照：照旧执行
	for name, snap := range map[string]*cluster.ClusterSnapshot{
		model.TargetCheckNotCollected: {StaleKinds: []cluster.StaleKind{{Kind: cluster.StaleKindDeployments, Unavailable: true}}},
		model.TargetCheckNoSnapshot:   nil,
	} {
		h := newHarness(t)
		p := h.propose(t, memChange("1Gi"))
		h.setSnap(snap)
		if got := h.approveAndWait(t, p.ID); got.Status != model.PlanWatching {
			t.Errorf("%s：照旧执行：%s", name, got.Status)
		}
	}
	reasons := map[string]bool{}
	for _, m := range logLines(buf, "批准时没核对改动的对象与容器") {
		if !strings.HasPrefix(fmt.Sprint(m["plan"]), "plan-") || m["target"] != "data/deployment/db" {
			t.Errorf("日志带方案与对象：%v", m)
		}
		reasons[fmt.Sprint(m["reason"])] = true
	}
	if !reasons[model.TargetCheckNotCollected] || !reasons[model.TargetCheckNoSnapshot] {
		t.Errorf("日志要记下没核对的原因：%v（全部：%s）", reasons, buf.String())
	}
}

// 3 档白名单里的方案自己批准时对象不在：留在待批准，审计记 409（不当成执行失败）；同一份报告里别的照常自己执行
func TestPlan_AutoApproveTargetMissing(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.autoReady(PlanPolicy{Propose: true, AutoExecute: true, MaxAutoPerReport: 2, Allowlist: []model.AutonomyRule{
		{Change: model.ChangeRestart, TargetKinds: []string{"Deployment"}},
	}})
	if err := h.svc.ProposeFromReport(ctx, "c1", "inc-1", 7, []model.InvestigationProposal{
		{Title: "重启 web", Change: &model.PlanChange{Kind: model.ChangeRestart, Target: target("Deployment", "web")}},
		{Title: "重启 db", Change: &model.PlanChange{Kind: model.ChangeRestart, Target: target("Deployment", "db")}},
	}); err != nil {
		t.Fatal(err)
	}
	h.svc.wg.Wait()
	list, _ := plansIn(h.svc, ctx, "c1", "inc-1")
	status := map[string]string{}
	for _, p := range list {
		status[p.Change.Target.Name] = p.Status
	}
	if status["web"] != model.PlanProposed || status["db"] != model.PlanWatching {
		t.Fatalf("web 不在快照里留在待批准，db 照常执行：%v", status)
	}
	h.audit.mu.Lock()
	defer h.audit.mu.Unlock()
	if len(h.audit.logs) != 2 {
		t.Fatalf("两条都记审计：%+v", h.audit.logs)
	}
	for _, l := range h.audit.logs {
		if !l.Success && (l.StatusCode != 409 || l.ErrorMessage != model.PlanHeldTargetMissing) {
			t.Errorf("对象不在记 409、不是 500：%+v", l)
		}
	}
	if h.audit.logs[0].Success || !h.audit.logs[1].Success {
		t.Errorf("web 没执行、db 执行了：%+v", h.audit.logs)
	}
}

// 要改的是 sidecar：明说还不能在这里改，⛔ 不建方案（照主容器的写法改会新加一个同名的主容器）、不说成没有这个容器
func TestSidecarNotEditable(t *testing.T) {
	h := newHarness(t)
	snap := targetSnap()
	for i := range snap.Deployments {
		if snap.Deployments[i].Summary.Name == "db" {
			snap.Deployments[i].Template.Sidecars = []cluster.ContainerDetail{{Name: "store", Image: "store:v1", Limits: map[string]string{"memory": "4Gi"}}}
		}
	}
	h.setSnap(snap)
	for name, c := range map[string]model.PlanChange{
		"换镜像": {Kind: model.ChangeUpdateImage, Target: target("Deployment", "db"), Container: "store", Image: "store:v2"},
		"改资源": {Kind: model.ChangeSetResources, Target: target("Deployment", "db"), Container: "store", Limits: map[string]string{"memory": "8Gi"}},
	} {
		if got := TargetInSnapshot(snap, c); !got.ContainerIsSidecar || !got.Missing() {
			t.Errorf("%s：核对 %+v", name, got)
		}
		_, err := h.svc.ProposeChange(context.Background(), "c1", model.PlanSourceManual, c, "alice")
		if !errors.Is(err, model.ErrPlanInvalid) || !strings.Contains(err.Error(), "sidecar") || !strings.Contains(err.Error(), "store") {
			t.Errorf("%s：建方案 %v", name, err)
		}
	}
	// 主容器照旧能建
	if _, err := h.svc.ProposeChange(context.Background(), "c1", model.PlanSourceManual, *memChange("1Gi"), "alice"); err != nil {
		t.Errorf("主容器：%v", err)
	}
}
