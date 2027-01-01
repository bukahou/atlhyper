package convert

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

func svcWith(selector map[string]string, b *cluster.ServiceBackends) cluster.Service {
	return cluster.Service{Summary: cluster.ServiceSummary{Name: "api", Namespace: "shop", Type: "ClusterIP"}, Selector: selector, Backends: b}
}

func backends(ready, total int) *cluster.ServiceBackends {
	return &cluster.ServiceBackends{Summary: cluster.BackendSummary{Ready: ready, Total: total}}
}

func TestServiceStatus(t *testing.T) {
	sel := map[string]string{"app": "api"}
	for name, c := range map[string]struct {
		svc  cluster.Service
		want model.ViewStatus
	}{
		"都就绪":     {svcWith(sel, backends(3, 3)), model.ViewStatus{Tone: model.ToneOK, Code: "ready"}},
		"部分就绪":    {svcWith(sel, backends(1, 3)), model.ViewStatus{Tone: model.ToneWarn, Code: "partial"}},
		"一个都没就绪":  {svcWith(sel, backends(0, 2)), model.ViewStatus{Tone: model.ToneCrit, Code: "no_ready"}},
		"选不到 Pod": {svcWith(sel, backends(0, 0)), model.ViewStatus{Tone: model.ToneWarn, Code: "no_pods"}},
		"没有选择器":   {svcWith(nil, nil), model.ViewStatus{Tone: model.ToneOK, Code: "no_selector"}},
		"没有选择器、手配端点都就绪": {svcWith(nil, backends(2, 2)), model.ViewStatus{Tone: model.ToneOK, Code: "ready"}},
		"没有选择器、手配端点没就绪": {svcWith(nil, backends(0, 1)), model.ViewStatus{Tone: model.ToneCrit, Code: "no_ready"}},
		"没有选择器、没有端点":    {svcWith(nil, backends(0, 0)), model.ViewStatus{Tone: model.ToneOK, Code: "no_selector"}},
		"没有后端信息":        {svcWith(sel, nil), model.ViewStatus{Tone: model.ToneUnknown, Code: "unknown"}},
	} {
		if got := ServiceStatus(&c.svc); got != c.want {
			t.Errorf("%s：%+v", name, got)
		}
	}
}

func TestIngressItems_BackendStatus(t *testing.T) {
	ing := cluster.Ingress{
		Summary: cluster.IngressSummary{Name: "web", Namespace: "shop"},
		Spec: cluster.IngressSpec{Rules: []cluster.IngressRule{{Host: "shop.example.com", Paths: []cluster.IngressPath{
			{Path: "/", Backend: &cluster.IngressBackend{Type: "Service", Service: &cluster.IngressServiceBackend{Name: "api", PortNumber: 80}}},
			{Path: "/old", Backend: &cluster.IngressBackend{Type: "Service", Service: &cluster.IngressServiceBackend{Name: "gone", PortNumber: 80}}},
		}}}},
	}
	services := []cluster.Service{svcWith(map[string]string{"app": "api"}, backends(0, 2))}
	rows := IngressItems([]cluster.Ingress{ing}, services)
	if len(rows) != 2 || rows[0].Status.Code != "backend_down" || rows[0].Status.Tone != model.ToneCrit || rows[1].Status.Code != "backend_missing" {
		t.Errorf("%+v", rows)
	}
}

func TestStorageStatus(t *testing.T) {
	for phase, want := range map[string]model.ViewStatus{
		"Bound": {Tone: model.ToneOK, Code: "bound"}, "Available": {Tone: model.ToneOK, Code: "available"},
		"Released": {Tone: model.ToneWarn, Code: "released"}, "Failed": {Tone: model.ToneCrit, Code: "failed"}, "": {Tone: model.ToneUnknown, Code: "unknown"},
	} {
		if got := PVItem(&cluster.PersistentVolume{Phase: phase}).Status; got != want {
			t.Errorf("PV %q：%+v", phase, got)
		}
	}
	for phase, want := range map[string]model.ViewStatus{
		"Bound": {Tone: model.ToneOK, Code: "bound"}, "Pending": {Tone: model.ToneWarn, Code: "pending"}, "Lost": {Tone: model.ToneCrit, Code: "lost"},
	} {
		if got := PVCItem(&cluster.PersistentVolumeClaim{Phase: phase}).Status; got != want {
			t.Errorf("PVC %q：%+v", phase, got)
		}
	}
}

// 配额：每项的已用 / 上限与占比（占比高的在前，读不懂的排最后），整体状态看最高的一项
func TestResourceQuotaItem_Usage(t *testing.T) {
	q := &cluster.ResourceQuota{Name: "data-quota", Namespace: "data",
		Hard: map[string]string{"requests.cpu": "4", "requests.memory": "8Gi", "pods": "20", "count/x": "abc"},
		Used: map[string]string{"requests.cpu": "1200m", "requests.memory": "7680Mi", "pods": "6"}}
	got := ResourceQuotaItem(q)
	if got.Status != (model.ViewStatus{Tone: model.ToneWarn, Code: "near_limit"}) {
		t.Errorf("状态 %+v", got.Status)
	}
	var order []string
	for _, u := range got.Usage {
		order = append(order, u.Resource)
	}
	if len(got.Usage) != 4 || got.Usage[0].Resource != "requests.memory" || *got.Usage[0].Ratio != 0.9375 || got.Usage[3].Resource != "count/x" || got.Usage[3].Ratio != nil {
		t.Errorf("用量 %v %+v", order, got.Usage)
	}
	full := &cluster.ResourceQuota{Hard: map[string]string{"pods": "2"}, Used: map[string]string{"pods": "2"}}
	if s := ResourceQuotaItem(full).Status; s.Code != "at_limit" || s.Tone != model.ToneCrit {
		t.Errorf("满了 %+v", s)
	}
}
