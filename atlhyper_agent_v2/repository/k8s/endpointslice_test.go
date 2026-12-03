package k8s

import (
	"testing"

	"AtlHyper/model_v3/cluster"

	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func slice(ns, svc string, eps []discoveryv1.Endpoint, ports ...discoveryv1.EndpointPort) discoveryv1.EndpointSlice {
	return discoveryv1.EndpointSlice{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: svc + "-x", Labels: map[string]string{discoveryv1.LabelServiceName: svc}},
		Endpoints:  eps, Ports: ports,
	}
}

func port(name string, p int32) discoveryv1.EndpointPort {
	proto := corev1.ProtocolTCP
	return discoveryv1.EndpointPort{Name: &name, Port: &p, Protocol: &proto}
}

// 按 kubernetes.io/service-name 挂到同命名空间的 Service；多个分片合并，地址去重；就绪为空按就绪算；没有分片的 Service 不动
func TestAttachBackends(t *testing.T) {
	node := "worker-1"
	services := []cluster.Service{
		{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "web"}},
		{Summary: cluster.ServiceSummary{Namespace: "other", Name: "web"}},
		{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "external-db"}}, // 没有选择器、手工维护的分片
	}
	slices := []discoveryv1.EndpointSlice{
		slice("shop", "web", []discoveryv1.Endpoint{
			{Addresses: []string{"10.0.0.1"}, Conditions: discoveryv1.EndpointConditions{Ready: boolPtr(true)}, NodeName: &node,
				TargetRef: &corev1.ObjectReference{Kind: "Pod", Namespace: "shop", Name: "web-a"}},
			{Addresses: []string{"10.0.0.2"}, Conditions: discoveryv1.EndpointConditions{Ready: boolPtr(false), Terminating: boolPtr(true)}},
		}, port("http", 8080)),
		slice("shop", "web", []discoveryv1.Endpoint{
			{Addresses: []string{"10.0.0.1"}, Conditions: discoveryv1.EndpointConditions{Ready: boolPtr(true)}}, // 换分片时同一地址出现两次
			{Addresses: []string{"10.0.0.3"}}, // 就绪为空：按就绪算
		}, port("http", 8080)),
		slice("shop", "external-db", []discoveryv1.Endpoint{{Addresses: []string{"192.0.2.10"}, Conditions: discoveryv1.EndpointConditions{Ready: boolPtr(true)}}}, port("", 5432)),
		{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "orphan"}}, // 没有服务标签：不认
	}
	AttachBackends(services, slices)

	web := services[0].Backends
	if web == nil || web.Summary.Total != 3 || web.Summary.Ready != 2 || web.Summary.NotReady != 1 || web.Summary.Slices != 2 {
		t.Fatalf("shop/web 合并两个分片、地址去重：%+v", web)
	}
	if len(web.Ports) != 1 || web.Ports[0].Port != 8080 || web.Ports[0].Name != "http" || web.Ports[0].Protocol != "TCP" {
		t.Errorf("端口去重：%+v", web.Ports)
	}
	if e := web.Endpoints[0]; e.Address != "10.0.0.1" || !e.Ready || e.NodeName != "worker-1" || e.TargetRef == nil || e.TargetRef.Name != "web-a" {
		t.Errorf("端点按地址排序、带节点与对象：%+v", e)
	}
	if services[1].Backends != nil {
		t.Errorf("别的命名空间的同名服务不挂：%+v", services[1].Backends)
	}
	if db := services[2].Backends; db == nil || db.Summary.Ready != 1 || db.Endpoints[0].Address != "192.0.2.10" {
		t.Errorf("没有选择器的服务也有后端：%+v", db)
	}
}

// 端点太多时只留前 maxBackendEndpoints 个（按地址），计数仍是全部
func TestAttachBackends_CapsEndpoints(t *testing.T) {
	eps := make([]discoveryv1.Endpoint, 0, maxBackendEndpoints+5)
	for i := 0; i < maxBackendEndpoints+5; i++ {
		eps = append(eps, discoveryv1.Endpoint{Addresses: []string{"10.1." + string(rune('a'+i/26)) + "." + string(rune('a'+i%26))}})
	}
	services := []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "big"}}}
	AttachBackends(services, []discoveryv1.EndpointSlice{slice("shop", "big", eps)})
	b := services[0].Backends
	if b.Summary.Total != maxBackendEndpoints+5 || len(b.Endpoints) != maxBackendEndpoints {
		t.Errorf("计数是全部、列表封顶：%d / %d", b.Summary.Total, len(b.Endpoints))
	}
}
