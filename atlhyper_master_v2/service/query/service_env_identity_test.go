package query

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 同一个（命名空间，服务名）两个环境，落在两个 K8s 命名空间（各一个同名 Deployment，dev 的有 2 个 Pod、prod 的 1 个）
func twoEnvServiceSnap() *cluster.ClusterSnapshot {
	rs := func(ns, name string) cluster.ReplicaSet {
		return cluster.ReplicaSet{CommonMeta: model_v3.CommonMeta{Namespace: ns, Name: name, OwnerKind: "Deployment", OwnerName: "checkout"}}
	}
	pod := func(ns, name, owner string) cluster.Pod {
		return cluster.Pod{Summary: cluster.PodSummary{Namespace: ns, Name: name, OwnerKind: "ReplicaSet", OwnerName: owner}}
	}
	return &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{
			{Summary: cluster.DeploymentSummary{Namespace: "shop-dev", Name: "checkout"}},
			{Summary: cluster.DeploymentSummary{Namespace: "shop-prod", Name: "checkout"}},
		},
		ReplicaSets: []cluster.ReplicaSet{rs("shop-dev", "checkout-1"), rs("shop-prod", "checkout-2")},
		Pods:        []cluster.Pod{pod("shop-dev", "checkout-1-a", "checkout-1"), pod("shop-dev", "checkout-1-b", "checkout-1"), pod("shop-prod", "checkout-2-a", "checkout-2")},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
			{Namespace: "shop", Name: "checkout", Environment: "dev", K8sNamespace: "shop-dev", Pod: "checkout-1-a", SpanCount: 10, SuccessRate: 1},
			{Namespace: "shop", Name: "checkout", Environment: "prod", K8sNamespace: "shop-prod", Pod: "checkout-2-a", SpanCount: 10, SuccessRate: 1},
		}},
	}
}

// 同一个（命名空间，服务名）的几个环境：状态、风险、源头标记、Pod 数、K8s 落点各算各的
func TestServiceList_EnvironmentsCountedSeparately(t *testing.T) {
	snap := twoEnvServiceSnap()
	risks := map[string]*aiops.EntityRisk{
		"shop/service/checkout@prod": {EntityKey: "shop/service/checkout@prod", RiskLevel: "high"},
		"shop/service/checkout@dev":  {EntityKey: "shop/service/checkout@dev", RiskLevel: "low"},
	}
	roots := rootsOf([]*aiops.Incident{{ID: "inc-1", RootCause: "shop/service/checkout@prod", Subject: "shop/service/checkout@prod"}})
	out := serviceListView(snap, risks, roots, recentReleases{}, apm.ServiceScope{})
	byEnv := map[string]model.ServiceRow{}
	for _, r := range out.Items {
		byEnv[r.Environment] = r
	}
	dev, prod := byEnv["dev"], byEnv["prod"]
	if prod.Status.Tone == model.ToneOK || dev.Status.Tone != model.ToneOK {
		t.Errorf("状态各算各的：dev %+v prod %+v", dev.Status, prod.Status)
	}
	if prod.IncidentID != "inc-1" || dev.IncidentID != "" {
		t.Errorf("源头只标那个环境：dev %q prod %q", dev.IncidentID, prod.IncidentID)
	}
	if dev.Pods == nil || dev.Pods.Total != 2 || prod.Pods == nil || prod.Pods.Total != 1 {
		t.Errorf("Pod 数各算各的：dev %+v prod %+v", dev.Pods, prod.Pods)
	}
	if dev.K8s == nil || *dev.K8s != (model.ServiceK8sRef{Namespace: "shop-dev", Kind: "Deployment", Workload: "checkout", Basis: "pod"}) {
		t.Errorf("dev 的落点：%+v", dev.K8s)
	}
	if prod.K8s == nil || prod.K8s.Namespace != "shop-prod" {
		t.Errorf("prod 的落点：%+v", prod.K8s)
	}
	if dev.DistinguishBy != model.DistinguishEnvironment || prod.DistinguishBy != model.DistinguishEnvironment {
		t.Errorf("同名的两行靠环境分开：dev %q prod %q", dev.DistinguishBy, prod.DistinguishBy)
	}
}

// 换键之前开的事件（源头是不带环境的旧键）：这个服务名下的每一行都照样标源头
func TestServiceList_LegacyRootMarksAllEnvironments(t *testing.T) {
	snap := twoEnvServiceSnap()
	roots := rootsOf([]*aiops.Incident{{ID: "inc-old", RootCause: "shop/service/checkout", Subject: "shop/service/checkout"}})
	for _, r := range serviceListView(snap, nil, roots, recentReleases{}, apm.ServiceScope{}).Items {
		if r.IncidentID != "inc-old" {
			t.Errorf("%s 行：%q", r.Environment, r.IncidentID)
		}
	}
}

// 认不出 K8s 对象时 k8s 为 null（不猜）
func TestServiceList_NoK8sObject(t *testing.T) {
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{{Namespace: "batch", Name: "importer", SpanCount: 1, SuccessRate: 1}}}}
	out := serviceListView(snap, nil, nil, recentReleases{}, apm.ServiceScope{})
	if len(out.Items) != 1 || out.Items[0].K8s != nil || out.Items[0].Pods != nil {
		t.Errorf("没对上 K8s 对象：%+v", out.Items)
	}
}

// 详情里工作负载的变更对象键（页面「最近的变更」直接用）：在落点的 K8s 命名空间里，不是服务的命名空间；
// 服务的命名空间与落点相同时照样是它（阳性对照）
func TestServiceDetail_WorkloadEntityAtPlacement(t *testing.T) {
	prod := "prod"
	d := serviceDetail(twoEnvServiceSnap(), "c1", "shop", "checkout", nil, &prod)
	if d == nil || d.Workload == nil || d.Workload.Entity != "shop-prod/deployment/checkout" {
		t.Fatalf("落点与服务的命名空间不同：%+v", d)
	}
	same := &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "checkout"}}},
		OTel:        &cluster.OTelSnapshot{APMServices: []apm.APMService{{Namespace: "shop", Name: "checkout", WorkloadKind: "Deployment", WorkloadName: "checkout", SpanCount: 10, SuccessRate: 1}}},
	}
	if d := serviceDetail(same, "c1", "shop", "checkout", nil, nil); d == nil || d.Workload == nil || d.Workload.Entity != "shop/deployment/checkout" {
		t.Errorf("两个命名空间相同：%+v", d)
	}
}
