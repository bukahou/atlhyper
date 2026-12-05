package actions

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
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
