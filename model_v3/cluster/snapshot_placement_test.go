package cluster

import (
	"testing"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
)

// 两个 K8s 命名空间里各有一个同名的 Deployment checkout；另有 StatefulSet ledger、没有工作负载的 Service 名
func placementSnapshot(rows ...apm.APMService) *ClusterSnapshot {
	rs := func(ns, name, owner string) ReplicaSet {
		return ReplicaSet{CommonMeta: model_v3.CommonMeta{Namespace: ns, Name: name, OwnerKind: "Deployment", OwnerName: owner}}
	}
	return &ClusterSnapshot{
		Deployments: []Deployment{
			{Summary: DeploymentSummary{Namespace: "shop", Name: "checkout"}},
			{Summary: DeploymentSummary{Namespace: "shop-dev", Name: "checkout"}},
		},
		StatefulSets: []StatefulSet{{Summary: StatefulSetSummary{Namespace: "shop-dev", Name: "ledger-db"}}},
		ReplicaSets:  []ReplicaSet{rs("shop", "checkout-1", "checkout"), rs("shop-dev", "checkout-2", "checkout")},
		Pods: []Pod{
			{Summary: PodSummary{Namespace: "shop", Name: "checkout-1-a", OwnerKind: "ReplicaSet", OwnerName: "checkout-1"}},
			{Summary: PodSummary{Namespace: "shop-dev", Name: "checkout-2-a", OwnerKind: "ReplicaSet", OwnerName: "checkout-2"}},
			{Summary: PodSummary{Namespace: "shop-dev", Name: "ledger-db-0", OwnerKind: "StatefulSet", OwnerName: "ledger-db"}},
		},
		OTel: &OTelSnapshot{APMServices: rows},
	}
}

// 对应规则四步：服务的命名空间（身份）与 K8s 命名空间（落点）不同；别的 K8s 命名空间里的同名 Deployment 不认错
func TestResolveServiceEnv_Rules(t *testing.T) {
	cases := []struct {
		name                         string
		row                          apm.APMService
		wantNs, wantKind, wantW, why string
	}{
		{"1 Pod 按所有者认（StatefulSet）", apm.APMService{Namespace: "team", Name: "ledger", K8sNamespace: "shop-dev", Pod: "ledger-db-0"},
			"shop-dev", "StatefulSet", "ledger-db", BasisPod},
		{"2 工作负载名在落点的 K8s 命名空间里认", apm.APMService{Namespace: "shop", Name: "checkout-api", K8sNamespace: "shop-dev", WorkloadKind: "Deployment", WorkloadName: "checkout"},
			"shop-dev", "Deployment", "checkout", BasisWorkload},
		{"3 同名退路在落点的 K8s 命名空间里找（服务命名空间 shop 里的同名 Deployment 不认）", apm.APMService{Namespace: "shop", Name: "checkout", K8sNamespace: "shop-dev"},
			"shop-dev", "Deployment", "checkout", BasisName},
		{"3 没有 K8s 命名空间时按服务的命名空间", apm.APMService{Namespace: "shop", Name: "checkout"},
			"shop", "Deployment", "checkout", BasisName},
	}
	for _, c := range cases {
		s := placementSnapshot(c.row)
		got := s.ResolveService(c.row.Namespace, c.row.Name)
		if got.K8sNamespace != c.wantNs || got.Kind != c.wantKind || got.Workload != c.wantW || got.Basis != c.why || len(got.Pods) != 1 ||
			got.Pods[0].Summary.Namespace != c.wantNs {
			t.Errorf("%s：%+v", c.name, got)
		}
	}
	// 4 认不出：不猜
	s := placementSnapshot(apm.APMService{Namespace: "team", Name: "billing", K8sNamespace: "shop-dev"})
	if got := s.ResolveService("team", "billing"); got.Workload != "" || got.Pods != nil || got.Basis != "" {
		t.Errorf("4 认不出：%+v", got)
	}
}

// 同一个（命名空间，服务名）两个环境落在不同的 K8s 命名空间：按环境各认各的；不分环境时几行落点不一致，不按哪一行认
func TestResolveServiceEnv_PerEnvironment(t *testing.T) {
	s := placementSnapshot(
		apm.APMService{Namespace: "shop", Name: "checkout", Environment: "dev", K8sNamespace: "shop-dev"},
		apm.APMService{Namespace: "shop", Name: "checkout", Environment: "prod", K8sNamespace: "shop"},
	)
	dev, prod := "dev", "prod"
	if got := s.ResolveServiceEnv("shop", "checkout", &dev); got.K8sNamespace != "shop-dev" || got.Pods[0].Summary.Name != "checkout-2-a" {
		t.Errorf("dev：%+v", got)
	}
	if got := s.ResolveServiceEnv("shop", "checkout", &prod); got.K8sNamespace != "shop" || got.Pods[0].Summary.Name != "checkout-1-a" {
		t.Errorf("prod：%+v", got)
	}
	if got := s.ResolveService("shop", "checkout"); got.K8sNamespace != "shop" {
		t.Errorf("不分环境时退回按服务的命名空间：%+v", got)
	}
}
