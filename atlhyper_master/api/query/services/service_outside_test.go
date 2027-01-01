package services

import (
	"testing"
	"time"

	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

// 外面的服务写着在哪几台机器上，没有 Pod、K8s 对象；集群里的没有这一项
func TestServiceOutside(t *testing.T) {
	ref := apm.ServiceRef{Namespace: "_outside", Name: "checkout"}
	otel := &cluster.OTelSnapshot{
		APMServices:     []apm.APMService{{Namespace: "_outside", Name: "checkout", RPS: 1, SuccessRate: 1, Machines: []string{"docker-01"}}, {Namespace: "shop", Name: "checkout", RPS: 1, SuccessRate: 1}},
		OutsideServices: []cluster.OutsideService{{ServiceRef: ref, Machines: []string{"docker-01"}, LastSeen: time.Date(2026, 12, 29, 6, 0, 0, 0, time.UTC)}},
		APMTopology:     &apm.Topology{Nodes: []apm.TopologyNode{{Id: "_outside/checkout", Name: "checkout", Namespace: "_outside", Type: "service"}, {Id: "shop/checkout", Name: "checkout", Namespace: "shop", Type: "service"}}},
	}
	snap := &cluster.ClusterSnapshot{OTel: otel, Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout", Type: "ClusterIP"}, Selector: map[string]string{"app": "checkout"}}},
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "checkout-1"}, Labels: map[string]string{"app": "checkout"}}}}
	for _, r := range serviceListView(snap, nil, nil, RecentReleases{}, apm.ServiceScope{}).Items {
		if outside := r.Namespace == "_outside"; outside != (r.Outside != nil) || outside && (r.Outside.Machines[0] != "docker-01" || r.Pods != nil || r.K8s != nil) || !outside && r.Pods == nil {
			t.Errorf("服务列表：%+v", r)
		}
	}
	for _, n := range serviceMap(snap, nil, nil).Nodes {
		if (n.Namespace == "_outside") != (n.Outside != nil) {
			t.Errorf("依赖图：%+v", n)
		}
	}
	otel.APMServices = nil // 闲着
	d := serviceDetail(snap, "c1", "_outside", "checkout", nil, nil)
	otel.KnownServiceEnvs = []apm.KnownServiceEnv{{Namespace: "_outside", Name: "checkout"}}
	if d == nil {
		d = serviceDetail(snap, "c1", "_outside", "checkout", nil, nil)
	}
	if d == nil || d.Service.Outside == nil || len(d.Service.Outside.Machines) != 1 || d.Workload != nil || d.Usage.CPU != nil || d.Service.Traced {
		t.Errorf("服务详情：%+v", d)
	}
}
