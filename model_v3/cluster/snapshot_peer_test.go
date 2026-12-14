package cluster

import (
	"reflect"
	"testing"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
)

// 被调方主机按 K8s Service 的 DNS 形态给出候选：短名在调用方的命名空间里，其余从名字里读命名空间
func TestPeerHostCandidates(t *testing.T) {
	ref := func(ns, name string) ServiceRef { return ServiceRef{Namespace: ns, Name: name} }
	for _, c := range []struct {
		host string
		want []ServiceRef
	}{
		{"checkout", []ServiceRef{ref("shop", "checkout")}},
		{"checkout:8080", []ServiceRef{ref("shop", "checkout")}},
		{"checkout.pay", []ServiceRef{ref("pay", "checkout")}},
		{"checkout.pay.svc", []ServiceRef{ref("pay", "checkout")}},
		{"checkout.pay.svc.cluster.local", []ServiceRef{ref("pay", "checkout")}},
		{"Checkout.Pay.svc.example.internal.:443", []ServiceRef{ref("pay", "checkout")}},
		{"db-0.store.pay.svc.cluster.local", []ServiceRef{ref("pay", "store")}},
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

func peerSnapshot() *ClusterSnapshot {
	return &ClusterSnapshot{
		Services: []Service{
			{Summary: ServiceSummary{Namespace: "shop", Name: "checkout"}},
			{Summary: ServiceSummary{Namespace: "pay", Name: "checkout"}},
			{Summary: ServiceSummary{Namespace: "shop", Name: "cart-svc"}, Selector: map[string]string{"app": "cart"}},
		},
		ReplicaSets: []ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "cart-1", OwnerKind: "Deployment", OwnerName: "cart"}}},
		Deployments: []Deployment{{Summary: DeploymentSummary{Namespace: "shop", Name: "cart"}}},
		Pods: []Pod{{Summary: PodSummary{Namespace: "shop", Name: "cart-1-a", OwnerKind: "ReplicaSet", OwnerName: "cart-1"}, Labels: map[string]string{"app": "cart"}}},
		OTel: &OTelSnapshot{APMServices: []apm.APMService{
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
		wantNs, wantName       string
		wantOK                 bool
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
		ns, name, ok := s.ResolvePeer("shop", c.peerService, c.host)
		if ns != c.wantNs || name != c.wantName || ok != c.wantOK {
			t.Errorf("%s：(%q, %q, %v)，want (%q, %q, %v)", c.name, ns, name, ok, c.wantNs, c.wantName, c.wantOK)
		}
	}
}
