package actions

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

func argoSnap(selfHeal bool) *cluster.ClusterSnapshot {
	return argoSnapWith(true, selfHeal)
}

func argoSnapWith(autoSync, selfHeal bool) *cluster.ClusterSnapshot {
	snap := deploySnap(2, "512Mi")
	snap.Deployments[0].Labels = map[string]string{cluster.ArgoInstanceLabel: "data-dev"}
	snap.ArgoApps = []cluster.ArgoApp{{Namespace: "argocd", Name: "data-dev", AutoSync: autoSync, SelfHeal: selfHeal, RepoURL: "https://git.example.com/infra.git", Path: "apps/data/dev"}}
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

	// 开了自动同步、没开自动纠偏：git 一有新提交就同步，集群里的改动同样会被改回 —— 与自动纠偏一样拦下
	h5 := newHarness(t)
	h5.snaps.snap = argoSnapWith(true, false)
	a5 := h5.propose(t, scaleChange(3))
	if a5.Argo == nil || !a5.Argo.Blocked || a5.Argo.Reverted || !a5.Argo.AutoSync || a5.Argo.SelfHeal {
		t.Errorf("开了自动同步：拦下，实际 %+v", a5.Argo)
	}
	if _, err := h5.svc.Approve(ctx, a5.ID, model.PlanActor{Name: "alice"}); !errors.Is(err, model.ErrPlanArgoManaged) {
		t.Errorf("开了自动同步：批准要拒绝：%v", err)
	}

	h3 := newHarness(t)
	h3.snaps.snap = argoSnapWith(false, false)
	s := h3.propose(t, scaleChange(3))
	if s.Argo == nil || s.Argo.Blocked || !s.Argo.Reverted || len(s.Argo.GitEdits) != 1 || s.Argo.GitEdits[0].Field != "spec.replicas" || s.Argo.GitEdits[0].Value != "3" {
		t.Errorf("没开自动同步：照常执行、提示下次同步会改回：%+v", s.Argo)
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

// 应用里忽略了的字段（如 HPA 管副本数时忽略 /spec/replicas）：开了 RespectIgnoreDifferences 的，改它留得住，不拦、也不用去 git 改；
// 没开的，自动纠偏不会因它触发，但下次同步会改回 —— 照常执行、提示会被改回
func TestPlan_ArgoIgnoredFields(t *testing.T) {
	snap := argoSnap(true)
	snap.ArgoApps[0].RespectIgnoreDifferences = true
	snap.ArgoApps[0].Ignored = []cluster.ArgoIgnore{{Group: "apps", Kind: "Deployment", JSONPointers: []string{"/spec/replicas"}}}

	if a := argoOf(snap, *scaleChange(3)); a == nil || a.Blocked || a.Reverted || len(a.GitEdits) != 0 {
		t.Errorf("副本数被忽略且保留：不拦、不用改 git：%+v", a)
	}
	if a := argoOf(snap, *memChange("1Gi")); a == nil || !a.Blocked {
		t.Errorf("没被忽略的字段照样拦：%+v", a)
	}
	snap.ArgoApps[0].RespectIgnoreDifferences = false
	if a := argoOf(snap, *scaleChange(3)); a == nil || a.Blocked || !a.Reverted || len(a.GitEdits) != 1 {
		t.Errorf("忽略了但同步时不保留：照常执行、下次同步改回：%+v", a)
	}
	// 按容器下标忽略的：/spec/template/spec/containers/0/resources 盖住下面所有资源字段
	snap.ArgoApps[0].RespectIgnoreDifferences = true
	snap.ArgoApps[0].Ignored = []cluster.ArgoIgnore{{Group: "apps", Kind: "Deployment", Name: "db", JSONPointers: []string{"/spec/template/spec/containers/0/resources"}}}
	if a := argoOf(snap, *memChange("1Gi")); a == nil || a.Blocked || len(a.GitEdits) != 0 {
		t.Errorf("容器资源整段被忽略：%+v", a)
	}
	snap.ArgoApps[0].Ignored[0].Name = "other"
	if a := argoOf(snap, *memChange("1Gi")); a == nil || !a.Blocked {
		t.Errorf("忽略的是别的对象：照样拦 %+v", a)
	}
}
