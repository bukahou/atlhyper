package codechanges

import (
	"context"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	modelv3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 服务的命名空间与工作负载所在的 K8s 命名空间不是一回事：服务 shop/gateway 跑在 K8s 命名空间 shop-run，
// 别的 K8s 命名空间里另有一个同名的 Deployment（不是它）
func placedSnapshot(serviceNs, k8sNs string) *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{
			{Summary: cluster.DeploymentSummary{Name: "gateway", Namespace: k8sNs}},
			{Summary: cluster.DeploymentSummary{Name: "gateway", Namespace: "other-run"}},
		},
		OTel: &cluster.OTelSnapshot{ServiceWorkloads: []apm.ServiceWorkload{{Namespace: serviceNs, Service: "gateway", K8sNamespace: k8sNs, Workload: "gateway"}}},
	}
}

func placedService(snap *cluster.ClusterSnapshot, items ...model.ChangeItem) *Service {
	return NewCodeChangeService(Deps{GitHub: &fakeGitHub{}, Scope: fakeScope{}, Repos: fakeRepos{{Repo: "team/gateway", Namespace: "shop", Service: "gateway"}},
		Changes: &fakeChanges{items: items}, Snapshots: fakeSnaps{snap}})
}

func rolloutOf(entity, at string) model.ChangeItem {
	it := rollout(at, "team/gateway:dev-aaaaaaa", "team/gateway:dev-bbbbbbb")
	it.Entity.Key = entity
	return it
}

// 按工作负载问（变更时间线、故障链的发布行）：工作负载在落点的 K8s 命名空间里，登记写的是服务的命名空间，
// 要从工作负载认回它承载的服务再比登记；别的 K8s 命名空间里的同名工作负载不算。两个命名空间相同时照样找得到（阳性对照）
func TestChanges_ByWorkloadPlacedInOtherNamespace(t *testing.T) {
	at := time.Date(2026, 12, 3, 4, 0, 0, 0, time.UTC)
	ask := func(snap *cluster.ClusterSnapshot, workload string) *model.CodeChanges {
		t.Helper()
		s := placedService(snap, rolloutOf(workload, "2026-12-03T04:00:00Z"))
		got, err := s.Changes(context.Background(), Query{ClusterID: "c1", Workload: workload, From: at.Add(-time.Second), To: at.Add(time.Second), ReleaseOnly: true})
		if err != nil {
			t.Fatalf("%s：%v", workload, err)
		}
		return got
	}
	if got := ask(placedSnapshot("shop", "shop-run"), "shop-run/deployment/gateway"); got.Repo != "team/gateway" || got.Method != model.CodeByRelease || len(got.Releases) != 1 {
		t.Errorf("落点与服务的命名空间不同：%+v", got)
	}
	if got := ask(placedSnapshot("shop", "shop-run"), "other-run/deployment/gateway"); got.Repo != "" || got.Reason != model.CodeNoRepo {
		t.Errorf("别的 K8s 命名空间里的同名工作负载不是这个服务：%+v", got)
	}
	if got := ask(placedSnapshot("shop", "shop"), "shop/deployment/gateway"); got.Repo != "team/gateway" || len(got.Releases) != 1 {
		t.Errorf("两个命名空间相同（阳性对照）：%+v", got)
	}
}

// 按服务问：工作负载按落点找；服务的 Pod 不全属于一个工作负载时，退路按 Pod 所在的 K8s 命名空间认 ReplicaSet 的属主
func TestChanges_ByServicePlacedInOtherNamespace(t *testing.T) {
	at := time.Date(2026, 12, 3, 4, 0, 0, 0, time.UTC)
	q := Query{ClusterID: "c1", Namespace: "shop", Service: "gateway", From: at.Add(-time.Second), To: at.Add(time.Second), ReleaseOnly: true}

	s := placedService(placedSnapshot("shop", "shop-run"), rolloutOf("shop-run/deployment/gateway", "2026-12-03T04:00:00Z"))
	if got, err := s.Changes(context.Background(), q); err != nil || got.Repo != "team/gateway" || len(got.Releases) != 1 || got.Releases[0].Workload != "shop-run/deployment/gateway" {
		t.Errorf("认得出工作负载：%+v %v", got, err)
	}

	for _, k8sNs := range []string{"shop-run", "shop"} { // 后一个是两个命名空间相同的阳性对照
		snap := splitPodsSnapshot(k8sNs)
		a, b := k8sNs+"/deployment/gateway-a", k8sNs+"/deployment/gateway-b"
		s := placedService(snap, rolloutOf(a, "2026-12-03T04:00:00Z"), rolloutOf(b, "2026-12-03T03:59:59Z"))
		got, err := s.Changes(context.Background(), q)
		if err != nil || len(got.Releases) != 2 {
			t.Fatalf("%s：Pod 分属两个工作负载：%+v %v", k8sNs, got, err)
		}
		workloads := []string{got.Releases[0].Workload, got.Releases[1].Workload}
		if !slices.Equal(workloads, []string{a, b}) {
			t.Errorf("%s：两个工作负载各自的发布：%v", k8sNs, workloads)
		}
	}
}

// 服务 shop/gateway 落在 k8sNs，K8s Service gateway 选中的两个 Pod 分属两个 Deployment（gateway-a、gateway-b）
func splitPodsSnapshot(k8sNs string) *cluster.ClusterSnapshot {
	pod := func(name, rs string) cluster.Pod {
		return cluster.Pod{Summary: cluster.PodSummary{Name: name, Namespace: k8sNs, OwnerKind: "ReplicaSet", OwnerName: rs}, Labels: map[string]string{"app": "gateway"}}
	}
	rs := func(name, owner string) cluster.ReplicaSet {
		return cluster.ReplicaSet{CommonMeta: modelv3.CommonMeta{Name: name, Namespace: k8sNs, OwnerKind: "Deployment", OwnerName: owner}}
	}
	return &cluster.ClusterSnapshot{
		Services:    []cluster.Service{{Summary: cluster.ServiceSummary{Name: "gateway", Namespace: k8sNs}, Selector: map[string]string{"app": "gateway"}}},
		ReplicaSets: []cluster.ReplicaSet{rs("gateway-a-1", "gateway-a"), rs("gateway-b-1", "gateway-b")},
		Pods:        []cluster.Pod{pod("gateway-a-1-x", "gateway-a-1"), pod("gateway-b-1-y", "gateway-b-1")},
		OTel:        &cluster.OTelSnapshot{APMServices: []apm.APMService{{Namespace: "shop", Name: "gateway", K8sNamespace: k8sNs}}},
	}
}
