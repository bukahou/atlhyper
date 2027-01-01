package chain

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// pickedDeploy「先看这次发布」点名的对象名；没有这一句为空串
func pickedDeploy(t *testing.T, items []model.ChangeItem, related, own map[string]bool) string {
	t.Helper()
	c := &model.IncidentChain{Window: model.ChainWindow{From: t0.Add(-8 * time.Minute).Format(time.RFC3339), To: t0.Add(25 * time.Minute).Format(time.RFC3339)}}
	onset := t0
	WithChanges(c, items, &onset, t0, "shop", time.Time{}, related, own)
	for _, p := range c.ChangeSummary {
		if p.Code == phrases.CodeChangesDeployBeforeOnset {
			return p.Params["name"].(string)
		}
	}
	return ""
}

// 同一次同步带出几条发布：事件主体（或成员的属主）自己的发布优先，哪怕别的服务的发布更晚；
// 同一时刻几条时取与主体最近的（主体自己的 > 成员的属主 > 只是同一个命名空间的），再按名字定序
func TestWithChanges_DeployBeforeOnsetPrefersSubject(t *testing.T) {
	rollout := func(name string, before time.Duration) model.ChangeItem {
		return change(changes.KindRollout, "shop", name, t0.Add(-before), "{}")
	}
	own := map[string]bool{"shop/deployment/favorite": true}
	related := map[string]bool{"shop/deployment/favorite": true, "shop/deployment/cart": true}

	sync := []model.ChangeItem{rollout("library", 2*time.Minute), rollout("favorite", 2*time.Minute), rollout("zeta", time.Minute)}
	if got := pickedDeploy(t, sync, related, own); got != "favorite" {
		t.Errorf("主体自己的发布优先（别的服务的更晚也不算）：%q", got)
	}
	tie := []model.ChangeItem{rollout("cart", 2*time.Minute), rollout("favorite", 2*time.Minute)}
	if got := pickedDeploy(t, tie, related, own); got != "favorite" {
		t.Errorf("同一时刻：主体自己的比成员的属主近：%q", got)
	}
	later := []model.ChangeItem{rollout("favorite", 2*time.Minute), rollout("cart", time.Minute)}
	if got := pickedDeploy(t, later, related, own); got != "cart" {
		t.Errorf("都与事件有关时取最近的一次：%q", got)
	}
	unrelated := []model.ChangeItem{rollout("library", 2*time.Minute), rollout("archive", 2*time.Minute), rollout("zeta", 3*time.Minute)}
	if got := pickedDeploy(t, unrelated, related, own); got != "archive" {
		t.Errorf("都与事件无关：取最近的，同一时刻按名字定序：%q", got)
	}
	// 主体自己的发布在别的 K8s 命名空间里（服务的命名空间与落点不同）也算；别的有关对象在别的命名空间里的照旧不点名
	elsewhere := []model.ChangeItem{change(changes.KindRollout, "shop-run", "favorite", t0.Add(-2*time.Minute), "{}"), rollout("library", time.Minute)}
	if got := pickedDeploy(t, elsewhere, related, map[string]bool{"shop-run/deployment/favorite": true}); got != "favorite" {
		t.Errorf("主体落在别的 K8s 命名空间：%q", got)
	}
	if got := pickedDeploy(t, []model.ChangeItem{change(changes.KindRollout, "edge", "cart", t0.Add(-time.Minute), "{}")}, map[string]bool{"edge/deployment/cart": true}, own); got != "" {
		t.Errorf("有关但不是主体自己的、在别的命名空间：%q", got)
	}
	// 阳性对照：只有一条同命名空间的发布时照旧点名；别的命名空间的不点名
	if got := pickedDeploy(t, []model.ChangeItem{rollout("library", 2*time.Minute)}, related, own); got != "library" {
		t.Errorf("只有一条：%q", got)
	}
	if got := pickedDeploy(t, []model.ChangeItem{change(changes.KindRollout, "edge", "gateway", t0.Add(-time.Minute), "{}")}, related, own); got != "" {
		t.Errorf("别的命名空间、与事件无关：%q", got)
	}
}

// 服务的命名空间与落点不同：主体（服务）自己的工作负载、故障链里服务那一行的工作负载、源头的命名空间都按落点的 K8s 命名空间认；
// 两者相同时照旧（阳性对照）
func TestSubjectKeys_ServicePlacedElsewhere(t *testing.T) {
	for _, k8sNs := range []string{"shop-run", "shop"} {
		snap := &cluster.ClusterSnapshot{
			Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: k8sNs, Name: "favorite"}}},
			OTel:        &cluster.OTelSnapshot{APMServices: []apm.APMService{{Namespace: "shop", Name: "favorite", K8sNamespace: k8sNs, WorkloadKind: "Deployment", WorkloadName: "favorite"}}},
		}
		want := k8sNs + "/deployment/favorite"
		if own := SubjectKeys("shop/service/favorite", snap); !own[want] || !own["shop/service/favorite"] {
			t.Errorf("%s：主体自己的对象：%v", k8sNs, own)
		}
		c := &model.IncidentChain{Lanes: []model.ChainLane{{Entity: model.ChainEntity{Kind: "service", Namespace: "shop", Name: "favorite"}}}}
		if related := RelatedKeys(c, "", snap); !related[want] {
			t.Errorf("%s：故障链里服务那一行的工作负载：%v", k8sNs, related)
		}
		if got := RootNamespace("shop/service/favorite", snap); got != k8sNs {
			t.Errorf("%s：源头的命名空间：%q", k8sNs, got)
		}
	}
	if got := RootNamespace("edge/deployment/gateway", nil); got != "edge" {
		t.Errorf("不是服务的源头照旧取键里的命名空间：%q", got)
	}
}
