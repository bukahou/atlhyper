package actions

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

func imageChange(image string) *model.PlanChange {
	return &model.PlanChange{Kind: model.ChangeUpdateImage, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}, Container: "postgres", Image: image}
}

// 待批准的换镜像方案：镜像仓库和现在的不同时写出两边；只是标签不同的不写。批准照旧放行，结果的通知也带上
func TestPlan_RepositoryChangeShown(t *testing.T) {
	h := newHarness(t)
	if p := h.propose(t, imageChange("docker.io/library/postgres:17")); p.RepositoryChange != nil {
		t.Errorf("只是标签不同：%+v", p.RepositoryChange)
	}
	p := h.propose(t, imageChange("ghcr.io/example/postgres:16"))
	want := model.PlanRepositoryChange{From: "docker.io/library/postgres", To: "ghcr.io/example/postgres"}
	if p.RepositoryChange == nil || *p.RepositoryChange != want {
		t.Fatalf("写出现在的与要换成的：%+v", p.RepositoryChange)
	}
	if got := h.approveAndWait(t, p.ID); got.Status != model.PlanWatching || got.RepositoryChange != nil {
		t.Errorf("批准照旧；批准之后不再提醒：%s %+v", got.Status, got.RepositoryChange)
	}
	h.clock = h.clock.Add(11 * time.Minute)
	tickAndSettle(h.svc)
	last := h.activity.list[len(h.activity.list)-1]
	if last.Plan == nil || last.Plan.Repository == nil || *last.Plan.Repository != (aiops.PlanRepository{From: want.From, To: want.To}) {
		t.Errorf("结果的通知带上仓库的变化：%s %+v", last.Kind, last.Plan)
	}
}
