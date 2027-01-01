package actions

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

func hpaSnap() *cluster.ClusterSnapshot {
	snap := deploySnap(2, "512Mi")
	snap.HPAs = []cluster.HorizontalPodAutoscaler{{Namespace: "data", Name: "db-hpa", TargetKind: "Deployment", TargetName: "db",
		MinReplicas: 2, MaxReplicas: 8, CurrentReplicas: 2, DesiredReplicas: 2}}
	return snap
}

// 调副本数而对象归 HPA 管：方案建得出、带上 HPA，批准被拒（调的数会被 HPA 改回）；别的改动不受影响
func TestPlan_HPAManaged(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.snaps.snap = hpaSnap()
	p := h.propose(t, scaleChange(3))
	if p.HPA == nil || p.HPA.Name != "db-hpa" || p.HPA.MinReplicas != 2 || p.HPA.MaxReplicas != 8 || p.HPA.CurrentReplicas != 2 || p.HPA.DesiredReplicas != 2 {
		t.Fatalf("待批准的方案带上 HPA：%+v", p.HPA)
	}
	if _, err := h.svc.Approve(ctx, p.ID, model.PlanActor{Name: "alice"}); !errors.Is(err, model.ErrPlanHPAManaged) {
		t.Errorf("批准要拒绝：%v", err)
	}
	if got, _ := h.svc.Get(ctx, p.ID); got.Status != model.PlanProposed || len(h.cmds.reqs) != 0 {
		t.Errorf("拒绝后仍是待批准、没下发：%s %d", got.Status, len(h.cmds.reqs))
	}

	h2 := newHarness(t)
	h2.snaps.snap = hpaSnap()
	m := h2.propose(t, memChange("1Gi"))
	if m.HPA != nil {
		t.Errorf("改资源不会被 HPA 改回：%+v", m.HPA)
	}
	if got := h2.approveAndWait(t, m.ID); got.Status != model.PlanWatching {
		t.Errorf("照常执行：%s", got.Status)
	}

	// 旧版 Agent 不带 hpas：说不准，不拦
	if p := newHarness(t).propose(t, scaleChange(3)); p.HPA != nil {
		t.Errorf("没有 HPA 的信息：不拦 %+v", p.HPA)
	}
}

// 3 档白名单里的「调副本数」对归 HPA 管的对象不自动执行（不占「一份报告最多自己执行几条」，也不记失败的审计）
func TestPlan_HPAManagedNotAutoExecuted(t *testing.T) {
	h := newHarness(t)
	h.snaps.snap = hpaSnap()
	h.snaps.snap.Deployments = append(h.snaps.snap.Deployments, cluster.Deployment{Summary: cluster.DeploymentSummary{Name: "web", Namespace: "data"}})
	h.autoReady(PlanPolicy{Propose: true, AutoExecute: true, MaxAutoPerReport: 1, Allowlist: []model.AutonomyRule{
		{Change: model.ChangeScale, TargetKinds: []string{"Deployment"}},
		{Change: model.ChangeRestart, TargetKinds: []string{"Deployment"}},
	}})
	restart := &model.PlanChange{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "web"}}
	if err := h.svc.ProposeFromReport(context.Background(), "c1", "inc-1", 7, []model.InvestigationProposal{
		{Title: "加副本", Change: scaleChange(3)}, {Title: "重启 web", Change: restart},
	}); err != nil {
		t.Fatal(err)
	}
	h.svc.wg.Wait()
	list, _ := plansIn(h.svc, context.Background(), "c1", "inc-1")
	var scale, other *model.ActionPlan
	for _, p := range list {
		if p.Change.Kind == model.ChangeScale {
			scale = p
		} else {
			other = p
		}
	}
	if scale == nil || scale.Status != model.PlanProposed || scale.HPA == nil {
		t.Fatalf("调副本数留在待批准：%+v", scale)
	}
	if other == nil || other.Status != model.PlanWatching {
		t.Errorf("同一份报告里白名单的另一条照常自己执行：%+v", other)
	}
	if len(h.audit.logs) != 1 || !h.audit.logs[0].Success {
		t.Errorf("只有执行了的那条记审计：%+v", h.audit.logs)
	}
}

func TestHPAFor(t *testing.T) {
	snap := hpaSnap()
	if h := HPAFor(snap, *scaleChange(3)); h == nil || h.Name != "db-hpa" {
		t.Errorf("调副本数：%+v", h)
	}
	if HPAFor(snap, *memChange("1Gi")) != nil || HPAFor(nil, *scaleChange(3)) != nil {
		t.Error("别的改动、没有快照：nil")
	}
	sts := *scaleChange(3)
	sts.Target.Kind = "StatefulSet"
	if HPAFor(snap, sts) != nil {
		t.Error("类型要对上")
	}
}
