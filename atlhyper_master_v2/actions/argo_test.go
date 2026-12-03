package actions

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

func argoSnap(selfHeal bool) *cluster.ClusterSnapshot {
	snap := deploySnap(2, "512Mi")
	snap.Deployments[0].Labels = map[string]string{cluster.ArgoInstanceLabel: "data-dev"}
	snap.ArgoApps = []cluster.ArgoApp{{Namespace: "argocd", Name: "data-dev", AutoSync: true, SelfHeal: selfHeal, RepoURL: "https://git.example.com/infra.git", Path: "apps/data/dev"}}
	return snap
}

// 归 Argo 管的对象：开了自动纠偏的，会改清单的改动不执行、只给 git 里该改的字段；没开的照常执行并提示会被改回；重启不改清单，照常
func TestPlan_ArgoManaged(t *testing.T) {
	h := newHarness(t)
	h.snaps.snap = argoSnap(true)
	ctx := context.Background()

	p := h.propose(t, memChange("1Gi"))
	a := p.Argo
	if a == nil || !a.PolicyKnown || !a.Blocked || a.App != "argocd/data-dev" || a.Path != "apps/data/dev" || len(a.GitEdits) != 1 ||
		a.GitEdits[0].Field != "spec.template.spec.containers[name=postgres].resources.limits.memory" || a.GitEdits[0].Value != "1Gi" {
		t.Fatalf("开了自动纠偏：不执行、给出 git 里该改的字段：%+v", a)
	}
	if _, err := h.svc.Approve(ctx, p.ID, model.PlanActor{Name: "alice"}); !errors.Is(err, model.ErrPlanArgoManaged) {
		t.Errorf("批准要拒绝：%v", err)
	}
	if got, _ := h.svc.Get(ctx, p.ID); got.Status != model.PlanProposed {
		t.Errorf("拒绝后仍是待批准：%s", got.Status)
	}

	h2 := newHarness(t)
	h2.snaps.snap = argoSnap(true)
	r := h2.propose(t, &model.PlanChange{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}})
	if r.Argo == nil || r.Argo.Blocked || len(r.Argo.GitEdits) != 0 {
		t.Errorf("重启不改清单：照常 %+v", r.Argo)
	}

	h3 := newHarness(t)
	h3.snaps.snap = argoSnap(false)
	s := h3.propose(t, scaleChange(3))
	if s.Argo == nil || s.Argo.Blocked || !s.Argo.Reverted || len(s.Argo.GitEdits) != 1 || s.Argo.GitEdits[0].Field != "spec.replicas" || s.Argo.GitEdits[0].Value != "3" {
		t.Errorf("没开自动纠偏：照常执行、提示下次同步会改回：%+v", s.Argo)
	}
	if got := h3.approveAndWait(t, s.ID); got.Status != model.PlanSucceeded && got.Status != model.PlanWatching {
		t.Errorf("照常执行：%s", got.Status)
	}

	// 注解指向读不到的应用：归 Argo 管，但策略不知道 —— 不拦，页面提醒
	h4 := newHarness(t)
	h4.snaps.snap.Deployments[0].Annotations = map[string]string{cluster.ArgoTrackingAnnotation: "data-dev:apps/Deployment:data/db"}
	u := h4.propose(t, scaleChange(3))
	if u.Argo == nil || u.Argo.PolicyKnown || u.Argo.Blocked || u.Argo.App != "data-dev" {
		t.Errorf("读不到策略：%+v", u.Argo)
	}
	// 不归 Argo 管：没有这一段
	if p := newHarness(t).propose(t, scaleChange(3)); p.Argo != nil {
		t.Errorf("不归 Argo 管：%+v", p.Argo)
	}
}
