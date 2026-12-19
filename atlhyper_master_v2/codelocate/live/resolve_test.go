package live

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/codelocate/imagemeta"
	modelv3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

const (
	digA = "sha256:aaaa000000000000000000000000000000000000000000000000000000000000"
	digB = "sha256:bbbb000000000000000000000000000000000000000000000000000000000000"
)

func ctr(name, image, digest string) cluster.PodContainerDetail {
	return cluster.PodContainerDetail{Name: name, Image: image, SpecImage: image, ImageID: "ghcr.io/example-org/" + name + "@" + digest}
}

func pod(ns, name, rs, node string, cs ...cluster.PodContainerDetail) cluster.Pod {
	return cluster.Pod{Summary: cluster.PodSummary{Namespace: ns, Name: name, OwnerKind: "ReplicaSet", OwnerName: rs, NodeName: node}, Containers: cs}
}

// snapAt 服务 shop/checkout@dev 的数据带着落点 k8sNs（服务命名空间与 K8s 命名空间可以不同）；Deployment checkout 在 k8sNs 里
func snapAt(k8sNs string, pods ...cluster.Pod) *cluster.ClusterSnapshot {
	rs := func(name string) cluster.ReplicaSet {
		return cluster.ReplicaSet{CommonMeta: modelv3.CommonMeta{Name: name, Namespace: k8sNs, OwnerKind: "Deployment", OwnerName: "checkout"}}
	}
	return &cluster.ClusterSnapshot{
		Nodes:       []cluster.Node{{Summary: cluster.NodeSummary{Name: "node-a"}, Info: cluster.NodeInfo{OperatingSystem: "linux", Architecture: "arm64"}}},
		ReplicaSets: []cluster.ReplicaSet{rs("checkout-1"), rs("checkout-2")},
		Pods:        pods,
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{{Namespace: "shop", Name: "checkout", Environment: "dev",
			K8sNamespace: k8sNs, WorkloadKind: "Deployment", WorkloadName: "checkout"}}},
	}
}

func noAnnotation(string, string, imagemeta.Platform) bool { return false }

// 服务命名空间 ≠ K8s 命名空间：按落点找 Pod（对照：两者相同时也找得到；另一个 K8s 命名空间里的同名 Pod 不算）
func TestServicePods_ByPlacement(t *testing.T) {
	for _, k8sNs := range []string{"shop-run", "shop"} {
		snap := snapAt(k8sNs,
			pod(k8sNs, "checkout-1-a", "checkout-1", "node-a", ctr("app", "ghcr.io/example-org/checkout:dev-1111111", digA)),
			pod("other", "checkout-1-z", "checkout-1", "node-a", ctr("app", "ghcr.io/example-org/checkout:dev-9999999", digB)))
		target, pods := ServicePods(snap, "shop", "checkout", "dev", nil, noAnnotation)
		if target.K8sNamespace != k8sNs || len(pods) != 1 || pods[0].Pod != "checkout-1-a" || pods[0].K8sNamespace != k8sNs {
			t.Fatalf("落点 %s：%+v %+v", k8sNs, target, pods)
		}
		p := pods[0]
		if p.Container != "app" || p.ContainerBasis != ContainerOnly || p.Digest != digA || p.Repository != "ghcr.io/example-org/app" ||
			p.ImageRef != "ghcr.io/example-org/checkout:dev-1111111" || p.Platform.Architecture != "arm64" || p.Kind != "Deployment" || p.Workload != "checkout" {
			t.Errorf("落点 %s 的 Pod：%+v", k8sNs, p)
		}
	}
}

// 多容器：数据带的容器名优先；没有时只有一个容器带 source 标注的认它；都认不准时不猜（容器为空、列出全部）
func TestServicePods_MultiContainer(t *testing.T) {
	snap := snapAt("shop", pod("shop", "checkout-1-a", "checkout-1", "node-a",
		ctr("app", "ghcr.io/example-org/checkout:dev-1111111", digA), ctr("proxy", "example/proxy:1.0", digB)))
	_, pods := ServicePods(snap, "shop", "checkout", "dev", []string{"app"}, noAnnotation)
	if pods[0].Container != "app" || pods[0].ContainerBasis != ContainerFromData {
		t.Errorf("数据带的容器名：%+v", pods[0])
	}
	hasSource := func(_, digest string, _ imagemeta.Platform) bool { return digest == digA }
	_, pods = ServicePods(snap, "shop", "checkout", "dev", nil, hasSource)
	if pods[0].Container != "app" || pods[0].ContainerBasis != ContainerFromAnnotation {
		t.Errorf("只有一个容器带 source 标注：%+v", pods[0])
	}
	_, pods = ServicePods(snap, "shop", "checkout", "dev", []string{"missing"}, noAnnotation)
	if pods[0].Container != "" || pods[0].Digest != "" || len(pods[0].Containers) != 2 {
		t.Errorf("认不准：不猜、列出全部容器：%+v", pods[0])
	}
}

// 滚动发布中：两个版本的 Pod 各自带自己的镜像
func TestServicePods_Rolling(t *testing.T) {
	snap := snapAt("shop",
		pod("shop", "checkout-1-a", "checkout-1", "node-a", ctr("app", "ghcr.io/example-org/checkout:dev-1111111", digA)),
		pod("shop", "checkout-2-a", "checkout-2", "node-a", ctr("app", "ghcr.io/example-org/checkout:dev-2222222", digB)),
		pod("shop", "checkout-2-b", "checkout-2", "node-x", ctr("app", "ghcr.io/example-org/checkout:dev-2222222", digB)))
	_, pods := ServicePods(snap, "shop", "checkout", "dev", nil, noAnnotation)
	by := map[string]int{}
	for _, p := range pods {
		by[p.Digest]++
	}
	if len(pods) != 3 || by[digA] != 1 || by[digB] != 2 {
		t.Errorf("两个版本各几个 Pod：%v", by)
	}
	for _, p := range pods {
		if p.Pod == "checkout-2-b" && p.Platform.Architecture != "" {
			t.Errorf("快照里没有的节点：平台不知道：%+v", p)
		}
	}
}

// 只有摘要的 imageID（本地构建）：仓库按 spec 里的镜像引用取
func TestServicePods_DigestOnlyImageID(t *testing.T) {
	c := ctr("app", "ghcr.io/example-org/checkout:dev-1111111", digA)
	c.ImageID = digA
	snap := snapAt("shop", pod("shop", "checkout-1-a", "checkout-1", "node-a", c))
	_, pods := ServicePods(snap, "shop", "checkout", "dev", nil, noAnnotation)
	if pods[0].Repository != "ghcr.io/example-org/checkout" || pods[0].Digest != digA {
		t.Errorf("只有摘要：%+v", pods[0])
	}
}
