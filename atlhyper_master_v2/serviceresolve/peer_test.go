package serviceresolve

import (
	"reflect"
	"testing"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"

	"AtlHyper/model_v3/cluster"
)

// 被调方主机按 K8s Service 的 DNS 形态给出候选：短名在调用方的命名空间里，其余从名字里读命名空间
func TestPeerHostCandidates(t *testing.T) {
	ref := func(ns, name string) cluster.ServiceRef { return cluster.ServiceRef{Namespace: ns, Name: name} }
	for _, c := range []struct {
		host string
		want []cluster.ServiceRef
	}{
		{"checkout", []cluster.ServiceRef{ref("shop", "checkout")}},
		{"checkout:8080", []cluster.ServiceRef{ref("shop", "checkout")}},
		{"checkout.pay", []cluster.ServiceRef{ref("pay", "checkout")}},
		{"checkout.pay.svc", []cluster.ServiceRef{ref("pay", "checkout")}},
		{"checkout.pay.svc.cluster.local", []cluster.ServiceRef{ref("pay", "checkout")}},
		{"Checkout.Pay.svc.example.internal.:443", []cluster.ServiceRef{ref("pay", "checkout")}},
		{"db-0.store.pay.svc.cluster.local", []cluster.ServiceRef{ref("pay", "store")}},
		{"api.example.com", nil},
		{"10.0.0.7", nil},
		{"10.0.0.7:8080", nil},
		{"[fd00::7]:8080", nil},
		{"fd00::7", nil},
		{"", nil},
	} {
		if got := PeerHostCandidates(c.host, "shop"); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q → %v, want %v", c.host, got, c.want)
		}
	}
}

func peerSnapshot() *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{
		Services: []cluster.Service{
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}},
			{Summary: cluster.ServiceSummary{Namespace: "pay", Name: "checkout"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "cart-svc"}, Selector: map[string]string{"app": "cart"}},
		},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "cart-1", OwnerKind: "Deployment", OwnerName: "cart"}}},
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "cart"}}},
		Pods:        []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "cart-1-a", OwnerKind: "ReplicaSet", OwnerName: "cart-1"}, Labels: map[string]string{"app": "cart"}}},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
			{Name: "cart-api", Namespace: "shop", Workload: "cart"},
			{Name: "ledger", Namespace: "shop"},
		}},
	}
}

// 认对端：主机按 DNS 形态认快照里真有的 Service 并落到链路名；同名不同命名空间不混；快照里没有的不认；
// 主机认不出时 peer.service 只在调用方的命名空间的链路里找
func TestResolvePeer(t *testing.T) {
	s := peerSnapshot()
	for _, c := range []struct {
		name, peerService, host string
		wantNs, wantName        string
		wantOK                  bool
	}{
		{"短名", "", "checkout", "shop", "checkout", true},
		{"带命名空间：另一个同名服务", "", "checkout.pay.svc.cluster.local:8443", "pay", "checkout", true},
		{"K8s Service 名落到链路名", "", "cart-svc.shop.svc.cluster.local", "shop", "cart-api", true},
		{"快照里没有的 Service", "", "inventory.shop", "", "", false},
		{"外部主机", "", "api.example.com", "", "", false},
		{"IP", "", "10.0.0.7", "", "", false},
		{"主机优先于 peer.service", "ledger", "checkout.pay", "pay", "checkout", true},
		{"主机认不出时认 peer.service（调用方命名空间的链路里有）", "ledger", "10.0.0.7", "shop", "ledger", true},
		{"peer.service 在调用方命名空间里没有", "billing", "", "", "", false},
		{"什么都没写", "", "", "", "", false},
	} {
		got, ok := Of(s).ResolvePeer(PeerCaller{Namespace: "shop", K8sNamespace: "shop"}, c.peerService, c.host)
		if got.Namespace != c.wantNs || got.Name != c.wantName || ok != c.wantOK {
			t.Errorf("%s：(%+v, %v)，want (%q, %q, %v)", c.name, got, ok, c.wantNs, c.wantName, c.wantOK)
		}
	}
}

// 服务命名空间（身份）与 K8s 命名空间（落点）不同：短主机名在调用方的 K8s 命名空间里认；认出的 K8s Service 按 K8s 落点
// 反查被调方的服务身份（命名空间、环境），⛔ 不把 K8s 命名空间当成被调方的服务命名空间；不在 K8s 里的调用方短主机名不认
func TestResolvePeer_K8sPlacement(t *testing.T) {
	s := &cluster.ClusterSnapshot{
		Services: []cluster.Service{
			{Summary: cluster.ServiceSummary{Namespace: "shop-dev", Name: "checkout", ClusterIP: "10.96.0.10"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop-prod", Name: "checkout", ClusterIP: "10.96.0.20"}, Spec: cluster.ServiceSpec{ClusterIPs: []string{"10.96.0.20", "fd00::20"}}},
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop-dev", Name: "db-headless", ClusterIP: "None"}},
		},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
			{Name: "checkout", Namespace: "shop", Environment: "dev", K8sNamespace: "shop-dev"},
			{Name: "checkout", Namespace: "shop", Environment: "prod", K8sNamespace: "shop-prod"},
			{Name: "gateway", Namespace: "shop", Environment: "dev", K8sNamespace: "shop-dev"},
		}},
	}
	dev := PeerCaller{Namespace: "shop", K8sNamespace: "shop-dev"}
	for _, c := range []struct {
		name   string
		caller PeerCaller
		host   string
		want   PeerTarget
		wantOK bool
	}{
		{"短名在调用方的 K8s 命名空间里认，身份按落点反查", dev, "checkout", PeerTarget{"shop", "checkout", "dev"}, true},
		{"带命名空间的主机", dev, "checkout.shop-prod.svc.cluster.local", PeerTarget{"shop", "checkout", "prod"}, true},
		{"ClusterIP", dev, "10.96.0.20:8080", PeerTarget{"shop", "checkout", "prod"}, true},
		{"双栈的第二个 ClusterIP", dev, "[fd00::20]:8080", PeerTarget{"shop", "checkout", "prod"}, true},
		{"Pod IP 与外部 IP 不认", dev, "10.244.1.7", PeerTarget{}, false},
		{"不在 K8s 里的调用方短名不认", PeerCaller{Namespace: "shop"}, "checkout", PeerTarget{}, false},
		{"不在 K8s 里的调用方 ClusterIP 照认", PeerCaller{Namespace: "shop"}, "10.96.0.10", PeerTarget{"shop", "checkout", "dev"}, true},
	} {
		got, ok := Of(s).ResolvePeer(c.caller, "", c.host)
		if got != c.want || ok != c.wantOK {
			t.Errorf("%s：(%+v, %v)，want (%+v, %v)", c.name, got, ok, c.want, c.wantOK)
		}
	}
	// peer.service：调用方服务命名空间里只有一个环境时带上它
	if got, ok := Of(s).ResolvePeer(dev, "gateway", ""); !ok || got != (PeerTarget{"shop", "gateway", "dev"}) {
		t.Errorf("peer.service：%+v %v", got, ok)
	}
	// 几个环境认不准时环境为空（不猜）
	if got, ok := Of(s).ResolvePeer(dev, "checkout", ""); !ok || got != (PeerTarget{"shop", "checkout", ""}) {
		t.Errorf("peer.service 几个环境：%+v %v", got, ok)
	}
}
