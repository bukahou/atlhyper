package convert

import (
	"testing"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

func TestServiceDetail_BackendsFromSelector(t *testing.T) {
	ready := []cluster.PodCondition{{Type: "Ready", Status: "True"}}
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		{Summary: cluster.PodSummary{Name: "b", Namespace: "shop"}, Labels: map[string]string{"app": "api"}, Status: cluster.PodStatus{Phase: "Running", PodIP: "10.0.0.2"}},
		{Summary: cluster.PodSummary{Name: "a", Namespace: "shop"}, Labels: map[string]string{"app": "api"}, Status: cluster.PodStatus{Phase: "Running", PodIP: "10.0.0.1", Conditions: ready}},
	}}
	svc := cluster.Service{Summary: cluster.ServiceSummary{Name: "api", Namespace: "shop", Type: "ClusterIP"}, Selector: map[string]string{"app": "api"},
		Ports: []cluster.ServicePort{{Port: 80, TargetPort: "8080", Protocol: "TCP"}}}
	got := K8sServiceDetail(&svc, snap, relatedNow)
	if got.Status.Code != "partial" || len(got.Backends) != 2 || got.Backends[0].Pod != "a" || !got.Backends[0].Ready || got.Ports[0].TargetPort != "8080" || got.Selector != "app=api" {
		t.Errorf("%+v", got)
	}
}

func TestNetworkPolicyDetail(t *testing.T) {
	np := &cluster.NetworkPolicy{Name: "allow", Namespace: "data", PodSelector: `{"matchLabels":{"app":"db"}}`, PolicyTypes: []string{"Ingress", "Egress"},
		IngressRules: []cluster.NetworkPolicyRule{{Peers: []cluster.NetworkPolicyPeer{{Type: "namespaceSelector", Selector: `{"matchLabels":{"team":"shop"}}`}, {Type: "ipBlock", CIDR: "10.0.0.0/8", Except: []string{"10.1.0.0/16"}}},
			Ports: []cluster.NetworkPolicyPort{{Protocol: "TCP", Port: "5432"}}}}}
	got := NetworkPolicyDetail(np)
	if got.PodSelector != "app=db" || got.Ingress != "listed" || got.Egress != "deny_all" {
		t.Errorf("方向 %+v", got)
	}
	r := got.IngressRules[0]
	if r.Peers[0].Type != "namespaces" || r.Peers[0].Selector != "team=shop" || r.Peers[1].Type != "ip_block" || r.Ports[0] != "5432/TCP" {
		t.Errorf("规则 %+v", r)
	}
	if d := NetworkPolicyDetail(&cluster.NetworkPolicy{}); d.Ingress != "listed" && d.Ingress != "deny_all" || d.Egress != "not_managed" {
		t.Errorf("没写 policyTypes：默认只管入站 %+v", d)
	}
}

func TestPVCDetail_UsedBy(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		{Summary: cluster.PodSummary{Name: "db-0", Namespace: "data"}, Volumes: []cluster.VolumeSpec{{Name: "data", Type: "PVC", Source: "db-data"}}},
		{Summary: cluster.PodSummary{Name: "web", Namespace: "data"}, Volumes: []cluster.VolumeSpec{{Name: "cfg", Type: "ConfigMap", Source: "db-data"}}},
	}}
	got := PVCDetail(&cluster.PersistentVolumeClaim{CommonMeta: model_v3.CommonMeta{Name: "db-data", Namespace: "data"}, Phase: "Bound", VolumeName: "pv-1"}, snap, relatedNow)
	if len(got.UsedBy) != 1 || got.UsedBy[0].Name != "db-0" || got.Volume == nil || got.Volume.Kind != "persistentvolume" || got.Status.Code != "bound" {
		t.Errorf("%+v", got)
	}
	pv := PVDetail(&cluster.PersistentVolume{CommonMeta: model_v3.CommonMeta{Name: "pv-1"}, Phase: "Bound", ClaimRefName: "db-data", ClaimRefNS: "data"}, snap, relatedNow)
	if pv.Claim == nil || pv.Claim.Name != "db-data" || len(pv.UsedBy) != 1 {
		t.Errorf("PV %+v", pv)
	}
}

func TestIngressDetail_WorstRule(t *testing.T) {
	ing := cluster.Ingress{Summary: cluster.IngressSummary{Name: "web", Namespace: "shop"}, Spec: cluster.IngressSpec{
		Rules: []cluster.IngressRule{{Host: "a.example.com", Paths: []cluster.IngressPath{{Path: "/", PathType: "Prefix", Backend: &cluster.IngressBackend{Type: "Service", Service: &cluster.IngressServiceBackend{Name: "gone", PortNumber: 80}}}}}},
		TLS:   []cluster.IngressTLS{{Hosts: []string{"a.example.com"}, SecretName: "a-tls"}}}}
	got := IngressDetail(&ing, nil)
	if got.Status.Code != "backend_missing" || got.Rules[0].PathType != "Prefix" || got.TLS[0].Secret != "a-tls" {
		t.Errorf("%+v", got)
	}
}
