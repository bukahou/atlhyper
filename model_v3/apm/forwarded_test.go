package apm

import "testing"

func placed(name, kind, workload, pod string) APMService {
	return APMService{Name: name, Namespace: "shop", K8sNamespace: "observability", WorkloadKind: kind, WorkloadName: workload, Workload: workload, Pod: pod}
}

func TestDropForwardedPlaces(t *testing.T) {
	rows := []APMService{
		placed("cart", "Deployment", "relay", "relay-1"), placed("checkout", "Deployment", "relay", "relay-2"), placed("orders", "Deployment", "relay", "relay-1"),
		placed("web", "Deployment", "web", "web-1"), placed("web-proxy", "Deployment", "web", "web-1"), // 旁边带着代理：不是转发
	}
	DropForwardedPlaces(rows)
	for _, r := range rows[:3] {
		if r.WorkloadName != "" || r.Pod != "" || r.K8sNamespace != "" || r.Workload != "" || r.Namespace != "shop" {
			t.Errorf("%s 还记在转发的那个工作负载上：%+v", r.Name, r)
		}
	}
	for _, r := range rows[3:] {
		if r.WorkloadName != "web" || r.Pod != "web-1" {
			t.Errorf("%s 的落点不该拿掉：%+v", r.Name, r)
		}
	}
}

// 同一个服务的几个环境算一个；没标落点的不凑数
func TestDropForwardedPlaces_CountsServices(t *testing.T) {
	rows := []APMService{placed("cart", "Deployment", "cart", "cart-1"), placed("cart", "Deployment", "cart", "cart-1"), placed("cart", "Deployment", "cart", "cart-2"),
		{Name: "a"}, {Name: "b"}, {Name: "c"}}
	rows[1].Environment, rows[2].Environment = "dev", "prod"
	DropForwardedPlaces(rows)
	if rows[0].Pod == "" || rows[2].WorkloadName == "" {
		t.Errorf("一个服务的三个环境被当成转发：%+v", rows[:3])
	}
}

func TestWithoutForwarded(t *testing.T) {
	rows := []ServiceWorkload{
		{Namespace: "shop", Service: "cart", K8sNamespace: "observability", Workload: "relay"}, {Namespace: "shop", Service: "checkout", K8sNamespace: "observability", Workload: "relay"},
		{Namespace: "shop", Service: "orders", K8sNamespace: "observability", Workload: "relay"}, {Namespace: "shop", Service: "web", Workload: "web"},
	}
	if out := WithoutForwarded(rows); len(out) != 1 || out[0].Service != "web" {
		t.Errorf("留下 %+v", out)
	}
}
