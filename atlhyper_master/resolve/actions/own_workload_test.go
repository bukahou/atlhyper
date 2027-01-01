package actions

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// ownSnap 同 targetSnap，只是 data/db 是 AtlHyper 自己的（它的容器读 AtlHyper 的凭据），并有上一次的镜像可回
func ownSnap() *cluster.ClusterSnapshot {
	snap := targetSnap()
	snap.Deployments[0].Template.Containers[0].Envs = []cluster.EnvVar{{Name: "MASTER_JWT_SECRET", ValueFrom: "secret:one"}}
	return snap
}

func ownChanges() map[string]model.PlanChange {
	return map[string]model.PlanChange{
		"换镜像":      {Kind: model.ChangeUpdateImage, Target: target("Deployment", "db"), Container: "postgres", Image: "postgres:17"},
		"回到上一次的镜像": {Kind: model.ChangeRollbackImage, Target: target("Deployment", "db"), Container: "postgres"},
		"改副本数":     *scaleChange(3),
	}
}

// AtlHyper 自己的工作负载：调查给的、手动建的，换镜像与改副本数都不建方案；重启与改资源照建
func TestPlan_OwnWorkloadNotProposed(t *testing.T) {
	ctx := context.Background()
	for name, change := range ownChanges() {
		h := newHarness(t)
		h.snaps.snap = ownSnap()
		if err := h.svc.ProposeFromReport(ctx, "c1", "inc-1", 7, []model.InvestigationProposal{{Title: name, Change: &change}}); err != nil {
			t.Fatal(err)
		}
		if plans, err := plansIn(h.svc, ctx, "c1", "inc-1"); err != nil || len(plans) != 0 {
			t.Errorf("%s：调查给的建成了 %d 份，err = %v", name, len(plans), err)
		}
		if _, err := h.svc.ProposeChange(ctx, "c1", model.PlanSourceManual, change, "alice"); !errors.Is(err, model.ErrPlanOwnWorkload) {
			t.Errorf("%s：手动建的 err = %v", name, err)
		}
	}
	for name, change := range map[string]model.PlanChange{
		"重启": {Kind: model.ChangeRestart, Target: target("Deployment", "db")}, "改资源": *memChange("1Gi"),
	} {
		h := newHarness(t)
		h.snaps.snap = ownSnap()
		if _, err := h.svc.ProposeChange(ctx, "c1", model.PlanSourceManual, change, "alice"); err != nil {
			t.Errorf("%s 应照建：%v", name, err)
		}
	}
}

// 早先建好的（那时还认不出）：批准时不执行，方案留在待批准
func TestPlan_OwnWorkloadNotApproved(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	p := h.propose(t, scaleChange(3))
	h.snaps.snap = ownSnap()
	if _, err := h.svc.Approve(ctx, p.ID, model.PlanActor{Name: "alice"}); !errors.Is(err, model.ErrPlanOwnWorkload) {
		t.Errorf("err = %v", err)
	}
	if got := h.get(t, p.ID); got.Status != model.PlanProposed || len(h.cmds.reqs) != 0 {
		t.Errorf("状态 = %s，下发了 %d 条", got.Status, len(h.cmds.reqs))
	}
}
