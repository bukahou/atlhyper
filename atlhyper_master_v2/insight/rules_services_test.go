package insight

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
)

var (
	stOK   = model.ViewStatus{Tone: model.ToneOK, Code: model.ServiceOK}
	stSlow = model.ViewStatus{Tone: model.ToneCrit, Code: model.ServiceSlow}
	stAff  = model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceAffected}
)

func TestServicesInsight(t *testing.T) {
	bad := servicesInsight(&model.ServiceListView{Items: []model.ServiceRow{
		{Name: "checkout", Status: stSlow}, {Name: "gateway", Status: stAff}, {Name: "auth", Status: stOK},
	}})
	if bad.Headline.Code != CodeServicesUnhealthy || bad.Headline.Params["bad"] != 2 || bad.Headline.Params["worst"] != "checkout" || bad.Tone != model.ToneCrit {
		t.Errorf("有不正常的：%+v", bad.Headline)
	}
	if len(bad.Detail) != 1 || bad.Detail[0].Params["count"] != 1 {
		t.Errorf("其余正常的个数：%+v", bad.Detail)
	}
	ok := servicesInsight(&model.ServiceListView{Items: []model.ServiceRow{
		{Name: "gateway", RPS: 900, P95Ms: 20, Status: stOK}, {Name: "checkout", RPS: 30, P95Ms: 286, Status: stOK},
	}})
	if ok.Headline.Code != CodeServicesOK || len(ok.Detail) != 2 || ok.Detail[0].Params["name"] != "gateway" || ok.Detail[1].Params["name"] != "checkout" {
		t.Errorf("都正常时说最忙与最慢的：%+v %+v", ok.Headline, ok.Detail)
	}
	if len(ok.Actions) != 1 || ok.Actions[0].Code != ActionViewMap {
		t.Errorf("按钮：%+v", ok.Actions)
	}
}

func TestServiceInsight(t *testing.T) {
	slow := serviceInsight(&model.ServiceDetailView{
		Service: model.ServiceRow{Traced: true, P95Ms: 1820, Status: stSlow, Pods: &model.ServicePods{Ready: 2, Total: 3}},
		Callees: []model.ServiceCall{{Name: "inventory-db", TimeSharePct: 92}},
	})
	codes := []string{slow.Headline.Code}
	for _, p := range slow.Detail {
		codes = append(codes, p.Code)
	}
	if len(codes) != 3 || codes[0] != CodeServiceSlow || codes[1] != CodeServiceTimeIn || codes[2] != CodeServicePodsNotReady {
		t.Errorf("变慢：%v", codes)
	}
	ok := serviceInsight(&model.ServiceDetailView{
		Service:    model.ServiceRow{Traced: true, P95Ms: 286, Status: stOK, Pods: &model.ServicePods{Ready: 3, Total: 3}},
		Operations: []model.ServiceOperation{{Name: "POST /checkout", P95Ms: 410}},
	})
	if ok.Headline.Code != CodeServiceOK || len(ok.Detail) != 1 || ok.Detail[0].Code != CodeServiceSlowestOp || ok.Tone != model.ToneOK {
		t.Errorf("正常时说最慢的接口：%+v %+v", ok.Headline, ok.Detail)
	}
	notReady := serviceInsight(&model.ServiceDetailView{Service: model.ServiceRow{Traced: true, Status: stOK, Pods: &model.ServicePods{Ready: 1, Total: 2}}})
	if notReady.Tone != model.ToneWarn {
		t.Errorf("有 Pod 没就绪时语气是注意：%s", notReady.Tone)
	}
	untraced := serviceInsight(&model.ServiceDetailView{Service: model.ServiceRow{Status: model.ViewStatus{Tone: model.ToneUnknown, Code: model.ServiceUnknown}, Pods: &model.ServicePods{Ready: 1, Total: 2}}})
	if untraced.Headline.Code != CodeServiceUntraced || len(untraced.Detail) != 1 || untraced.Detail[0].Code != CodeServicePodsNotReady {
		t.Errorf("没有链路数据：不报 P95，只说没有链路与 Pod 的情况：%+v %+v", untraced.Headline, untraced.Detail)
	}
}

func TestMapInsight(t *testing.T) {
	trouble := mapInsight(&model.ServiceMapView{
		Nodes: []model.ServiceMapNode{{ID: "e", Kind: "entry", Name: "shop.example.com", Status: model.ViewStatus{Code: model.ServiceUnknown}}, {ID: "shop/checkout", Kind: "service", Name: "checkout", Namespace: "shop", Status: stSlow}},
		Edges: []model.ServiceMapEdge{{Source: "e", Target: "shop/checkout"}},
	})
	if trouble.Headline.Code != CodeMapTrouble || trouble.Headline.Params["first"] != "checkout" || len(trouble.Actions) != 1 || trouble.Actions[0].Target.Ref != "shop/checkout" {
		t.Errorf("有自己出问题的服务：%+v %+v", trouble.Headline, trouble.Actions)
	}
	ok := mapInsight(&model.ServiceMapView{
		Nodes: []model.ServiceMapNode{{ID: "a", Kind: "service", Name: "gateway", Status: stOK}, {ID: "b", Kind: "service", Name: "catalog", Status: stOK}},
		Edges: []model.ServiceMapEdge{{Source: "a", Target: "b", RPS: 420}},
	})
	if ok.Headline.Code != CodeMapOK || ok.Headline.Params["calls"] != 1 || len(ok.Detail) != 1 || ok.Detail[0].Params["source"] != "gateway" {
		t.Errorf("都正常时说最忙的一条：%+v %+v", ok.Headline, ok.Detail)
	}
}

func TestServicesAndMapInsight_NoData(t *testing.T) {
	if got := servicesInsight(&model.ServiceListView{Items: []model.ServiceRow{}}); got.Headline.Code != CodeServicesNone || got.Tone != model.ToneUnknown {
		t.Errorf("没有链路数据时不说「都正常」：%+v", got)
	}
	if got := mapInsight(&model.ServiceMapView{}); got.Headline.Code != CodeMapNone || got.Tone != model.ToneUnknown {
		t.Errorf("没有拓扑时不说「都正常」：%+v", got)
	}
}

// 有进行中的事件时，服务列表与依赖图的结论句点出源头，按钮先到事件
func TestServicesAndMapInsight_IncidentRoot(t *testing.T) {
	calm := servicesInsight(&model.ServiceListView{Items: []model.ServiceRow{
		{Name: "gateway-dev", Namespace: "shop", RPS: 9, Status: stOK, IncidentID: "inc-1"}, {Name: "auth", Status: stOK},
	}})
	if calm.Headline.Code != CodeServicesRoot || calm.Headline.Params["name"] != "gateway-dev" || calm.Tone != model.ToneWarn {
		t.Errorf("状态都正常、但有进行中事件：标题点出源头：%+v %s", calm.Headline, calm.Tone)
	}
	if len(calm.Actions) == 0 || calm.Actions[0].Code != ActionViewIncident || calm.Actions[0].Target.Ref != "inc-1" {
		t.Errorf("按钮先到事件：%+v", calm.Actions)
	}
	bad := servicesInsight(&model.ServiceListView{Items: []model.ServiceRow{
		{Name: "checkout", Status: stSlow}, {Name: "gateway-dev", Status: stOK, IncidentID: "inc-2"},
	}})
	if bad.Headline.Code != CodeServicesUnhealthy || len(bad.Detail) == 0 || bad.Detail[0].Code != CodeServicesRoot || bad.Detail[0].Params["name"] != "gateway-dev" {
		t.Errorf("有不正常的：标题照旧，第一句补源头：%+v %+v", bad.Headline, bad.Detail)
	}
	if bad.Actions[0].Target.Ref != "inc-2" {
		t.Errorf("按钮先到事件：%+v", bad.Actions)
	}

	g := mapInsight(&model.ServiceMapView{
		Nodes: []model.ServiceMapNode{
			{ID: "entry:a.example.com", Kind: "entry", Name: "a.example.com", Status: stOK},
			{ID: "shop/gateway-dev", Kind: "service", Name: "gateway-dev", Namespace: "shop", Status: stOK},
			{ID: "shop/user-dev", Kind: "service", Name: "user-dev", Namespace: "shop", Status: stOK, IncidentID: "inc-3"},
		},
		Edges: []model.ServiceMapEdge{
			{Source: "entry:a.example.com", Target: "shop/gateway-dev", OnIncidentPath: true},
			{Source: "shop/gateway-dev", Target: "shop/user-dev", RPS: 2, TimeSharePct: 64, OnIncidentPath: true},
		},
	})
	if g.Headline.Code != CodeMapRoot || g.Headline.Params["name"] != "user-dev" || g.Tone != model.ToneWarn {
		t.Errorf("依赖图点出源头：%+v", g.Headline)
	}
	if len(g.Detail) == 0 || g.Detail[0].Code != CodeMapRootPath || g.Detail[0].Params["source"] != "gateway-dev" || g.Detail[0].Params["target"] != "user-dev" || g.Detail[0].Params["pct"] != 64.0 {
		t.Errorf("出事路径上时间花在哪一段：%+v", g.Detail)
	}
	if len(g.Actions) == 0 || g.Actions[0].Code != ActionViewIncident || g.Actions[0].Target.Ref != "inc-3" {
		t.Errorf("按钮先到事件：%+v", g.Actions)
	}
}
