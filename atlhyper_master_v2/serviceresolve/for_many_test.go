package serviceresolve

import (
	"fmt"
	"testing"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// manyServices n 个服务，各有一个 Deployment、一个 K8s Service（名字与链路名不同）与两个 Pod
func manyServices(n int) *cluster.ClusterSnapshot {
	s := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{}}
	for i := range n {
		name, ns := fmt.Sprintf("app-%d", i), fmt.Sprintf("team-%d", i%5)
		labels := map[string]string{"app": name}
		s.ReplicaSets = append(s.ReplicaSets, cluster.ReplicaSet{CommonMeta: model_v3.CommonMeta{Namespace: ns, Name: name + "-rs", OwnerKind: "Deployment", OwnerName: name}})
		s.Services = append(s.Services, cluster.Service{Summary: cluster.ServiceSummary{Namespace: ns, Name: name + "-svc"}, Selector: labels})
		for p := range 2 {
			s.Pods = append(s.Pods, cluster.Pod{Summary: cluster.PodSummary{Namespace: ns, Name: fmt.Sprintf("%s-rs-%d", name, p), OwnerKind: "ReplicaSet", OwnerName: name + "-rs"}, Labels: labels})
		}
		s.OTel.APMServices = append(s.OTel.APMServices, apm.APMService{Namespace: ns, Name: name, Environment: "prod", K8sNamespace: ns, WorkloadKind: "Deployment", WorkloadName: name})
	}
	return s
}

// ForMany 认出来的与每次现算的一样；落点只算一遍
func TestForMany_SameAnswersComputedOnce(t *testing.T) {
	s := manyServices(12)
	many := Of(s).ForMany()
	for i := range 12 {
		caller, host := PeerCaller{Namespace: "team-0", K8sNamespace: "team-0"}, fmt.Sprintf("app-%d-svc.team-%d.svc.cluster.local", i, i%5)
		want, wantOK := Of(s).ResolvePeer(caller, "", host)
		got, ok := many.ResolvePeer(caller, "", host)
		if !wantOK || want.Name != fmt.Sprintf("app-%d", i) {
			t.Fatalf("%s 现算认成 %+v（%v）", host, want, wantOK)
		}
		if got != want || ok != wantOK {
			t.Errorf("%s 认成 %+v（%v），现算是 %+v（%v）", host, got, ok, want, wantOK)
		}
	}
	first, second := many.tracedPlacements(), many.tracedPlacements()
	if len(first) != 12 || &first[0] != &second[0] {
		t.Errorf("落点算了不止一遍（%d 个）", len(first))
	}
}
