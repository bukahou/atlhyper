package actions

import (
	"errors"
	"slices"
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
