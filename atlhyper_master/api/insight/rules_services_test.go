package insight

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

var (
	stOK   = model.ViewStatus{Tone: model.ToneOK, Code: model.ServiceOK}
	stSlow = model.ViewStatus{Tone: model.ToneCrit, Code: model.ServiceSlow}
	stAff  = model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceAffected}
)

func TestServicesInsight(t *testing.T) {
	bad := servicesOf([]model.ServiceRow{
		{Name: "checkout", Status: stSlow}, {Name: "gateway", Status: stAff}, {Name: "auth", Status: stOK},
	})
	if bad.Headline.Code != phrases.CodeServicesUnhealthy || bad.Headline.Params["bad"] != 2 || bad.Headline.Params["worst"] != "checkout" || bad.Tone != model.ToneCrit {
		t.Errorf("有不正常的：%+v", bad.Headline)
	}
	if len(bad.Detail) != 1 || bad.Detail[0].Params["count"] != 1 {
		t.Errorf("其余正常的个数：%+v", bad.Detail)
	}
	ok := servicesOf([]model.ServiceRow{
		{Name: "gateway", RPS: 900, P95Ms: 20, Status: stOK}, {Name: "checkout", RPS: 30, P95Ms: 286, Status: stOK},
	})
	if ok.Headline.Code != phrases.CodeServicesOK || len(ok.Detail) != 2 || ok.Detail[0].Params["name"] != "gateway" || ok.Detail[1].Params["name"] != "checkout" {
		t.Errorf("都正常时说最忙与最慢的：%+v %+v", ok.Headline, ok.Detail)
	}
	if len(ok.Actions) != 1 || ok.Actions[0].Code != phrases.ActionViewMap {
		t.Errorf("按钮：%+v", ok.Actions)
	}
}

// servicesOf 这几行的清单（个数照清单自己数的）→ 服务页那句
func servicesOf(rows []model.ServiceRow) *model.Insight {
	return servicesInsight(&model.ServiceListView{Items: rows, Facets: model.ServiceFacets{Health: model.ServiceHealthOf(rows)}})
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
	if len(codes) != 3 || codes[0] != phrases.CodeServiceSlow || codes[1] != phrases.CodeServiceTimeIn || codes[2] != phrases.CodeServicePodsNotReady {
		t.Errorf("变慢：%v", codes)
	}
	ok := serviceInsight(&model.ServiceDetailView{
		Service:    model.ServiceRow{Traced: true, P95Ms: 286, Status: stOK, Pods: &model.ServicePods{Ready: 3, Total: 3}},
		Operations: []model.ServiceOperation{{Name: "POST /checkout", P95Ms: 410}},
	})
	if ok.Headline.Code != phrases.CodeServiceOK || len(ok.Detail) != 1 || ok.Detail[0].Code != phrases.CodeServiceSlowestOp || ok.Tone != model.ToneOK {
		t.Errorf("正常时说最慢的接口：%+v %+v", ok.Headline, ok.Detail)
	}
	few := serviceInsight(&model.ServiceDetailView{
		Service:    model.ServiceRow{Traced: true, P95Ms: 286, Status: stOK, Pods: &model.ServicePods{Ready: 3, Total: 3}},
		Operations: []model.ServiceOperation{{Name: "GET /today", Requests: 1, P95Ms: 345, FewRequests: true}},
	})
	if len(few.Detail) != 0 {
		t.Errorf("只请求过一次的不说成最慢的接口：%+v", few.Detail)
	}
	notReady := serviceInsight(&model.ServiceDetailView{Service: model.ServiceRow{Traced: true, Status: stOK, Pods: &model.ServicePods{Ready: 1, Total: 2}}})
	if notReady.Tone != model.ToneWarn {
		t.Errorf("有 Pod 没就绪时语气是注意：%s", notReady.Tone)
	}
	untraced := serviceInsight(&model.ServiceDetailView{Service: model.ServiceRow{Status: model.ViewStatus{Tone: model.ToneUnknown, Code: model.ServiceUnknown}, Pods: &model.ServicePods{Ready: 1, Total: 2}}})
	if untraced.Headline.Code != phrases.CodeServiceUntraced || len(untraced.Detail) != 1 || untraced.Detail[0].Code != phrases.CodeServicePodsNotReady {
		t.Errorf("没有链路数据：不报 P95，只说没有链路与 Pod 的情况：%+v %+v", untraced.Headline, untraced.Detail)
	}
	idle := serviceInsight(&model.ServiceDetailView{SeenInTraces: true})
	if idle.Headline.Code != phrases.CodeServiceNoRequests {
		t.Errorf("有链路数据、这段时间没有请求：不说没有链路数据：%+v", idle.Headline)
	}
	choose := serviceInsight(&model.ServiceDetailView{SeenInTraces: true, EnvironmentRequired: true, Environments: []model.ServiceEnvironment{{Name: "dev"}, {Name: "prod"}}})
	if choose.Headline.Code != phrases.CodeServiceEnvRequired || choose.Headline.Params["count"] != 2 {
		t.Errorf("几个环境、没说看哪个：%+v", choose.Headline)
	}
}

func TestMapInsight(t *testing.T) {
	trouble := mapInsight(&model.ServiceMapView{
		Nodes: []model.ServiceMapNode{{ID: "e", Kind: "entry", Name: "shop.example.com", Status: model.ViewStatus{Code: model.ServiceUnknown}}, {ID: "shop/checkout", Kind: "service", Name: "checkout", Namespace: "shop", Status: stSlow}},
		Edges: []model.ServiceMapEdge{{Source: "e", Target: "shop/checkout"}},
	})
	if trouble.Headline.Code != phrases.CodeMapTrouble || trouble.Headline.Params["first"] != "checkout" || len(trouble.Actions) != 1 || trouble.Actions[0].Target.Ref != "shop/checkout" {
		t.Errorf("有自己出问题的服务：%+v %+v", trouble.Headline, trouble.Actions)
	}
	ok := mapInsight(&model.ServiceMapView{
		Nodes: []model.ServiceMapNode{{ID: "a", Kind: "service", Name: "gateway", Status: stOK}, {ID: "b", Kind: "service", Name: "catalog", Status: stOK}},
		Edges: []model.ServiceMapEdge{{Source: "a", Target: "b", RPS: 420}},
	})
	if ok.Headline.Code != phrases.CodeMapOK || ok.Headline.Params["calls"] != 1 || len(ok.Detail) != 1 || ok.Detail[0].Params["source"] != "gateway" {
		t.Errorf("都正常时说最忙的一条：%+v %+v", ok.Headline, ok.Detail)
	}
}

// 线的色调与结论句同一个判断：服务自己都正常、但有调用的线是 warn / crit 时，不说「都正常」，点出最重的那一条
func TestMapInsight_FailingCallEdge(t *testing.T) {
	nodes := []model.ServiceMapNode{
		{ID: "entry:shop.example.com", Kind: "entry", Name: "shop.example.com", Status: stOK},
		{ID: "shop/gateway", Kind: "service", Name: "gateway", Namespace: "shop", Status: stOK},
		{ID: "shop/checkout", Kind: "service", Name: "checkout", Namespace: "shop", Status: stOK},
		{ID: "shop/payment", Kind: "service", Name: "payment", Namespace: "shop", Status: stOK},
		{ID: "db:orders", Kind: "database", Name: "orders", Status: stOK},
	}
	g := mapInsight(&model.ServiceMapView{Nodes: nodes, Edges: []model.ServiceMapEdge{
		{Source: "entry:shop.example.com", Target: "shop/gateway", Tone: model.ToneOK},
		{Source: "shop/gateway", Target: "shop/checkout", RPS: 3, Tone: model.ToneWarn},
		{Source: "shop/checkout", Target: "shop/payment", RPS: 0.01, Tone: model.ToneWarn},
		{Source: "shop/checkout", Target: "db:orders", RPS: 5, Tone: model.ToneOK},
	}})
	if g.Headline.Code != phrases.CodeMapCallsFailing || g.Tone != model.ToneWarn {
		t.Fatalf("有 warn 的线时不该说都正常：%s %+v", g.Tone, g.Headline)
	}
	if g.Headline.Params["count"] != 2 || g.Headline.Params["source"] != "gateway" || g.Headline.Params["target"] != "checkout" {
		t.Errorf("点出几条、先看哪条（同样重时流量大的在前）：%+v", g.Headline.Params)
	}
	if len(g.Detail) != 0 {
		t.Errorf("有问题时不再说最忙的一条：%+v", g.Detail)
	}

	crit := mapInsight(&model.ServiceMapView{Nodes: nodes, Edges: []model.ServiceMapEdge{
		{Source: "shop/gateway", Target: "shop/checkout", RPS: 3, Tone: model.ToneWarn},
		{Source: "shop/checkout", Target: "shop/payment", RPS: 0.01, Tone: model.ToneCrit},
	}})
	if crit.Tone != model.ToneCrit || crit.Headline.Params["source"] != "checkout" || crit.Headline.Params["target"] != "payment" {
		t.Errorf("有 crit 的线：色调取最重的、先看 crit 的那条：%s %+v", crit.Tone, crit.Headline.Params)
	}
}

// 都正常时数的是图上画的全部线（入口到服务的、服务到数据库的、流量取整后为 0 的都算），与图上的线条数一致
func TestMapInsight_CallsCountMatchesDrawnLines(t *testing.T) {
	g := mapInsight(&model.ServiceMapView{
		Nodes: []model.ServiceMapNode{
			{ID: "entry:shop.example.com", Kind: "entry", Name: "shop.example.com", Status: stOK},
			{ID: "shop/gateway", Kind: "service", Name: "gateway", Namespace: "shop", Status: stOK},
			{ID: "shop/checkout", Kind: "service", Name: "checkout", Namespace: "shop", Status: stOK},
			{ID: "db:orders", Kind: "database", Name: "orders", Status: stOK},
		},
		Edges: []model.ServiceMapEdge{
			{Source: "entry:shop.example.com", Target: "shop/gateway", Tone: model.ToneOK},
			{Source: "shop/gateway", Target: "shop/checkout", RPS: 0, Tone: model.ToneOK},
			{Source: "shop/checkout", Target: "db:orders", RPS: 5, Tone: model.ToneOK},
		},
	})
	if g.Headline.Code != phrases.CodeMapOK || g.Tone != model.ToneOK || g.Headline.Params["calls"] != 3 {
		t.Errorf("条数应等于图上画的线：%s %+v", g.Tone, g.Headline)
	}
	if len(g.Detail) != 1 || g.Detail[0].Params["source"] != "checkout" || g.Detail[0].Params["target"] != "orders" {
		t.Errorf("最忙的一条照旧：%+v", g.Detail)
	}
}

// 只有数据库的调用在失败时，不说成「服务自己出了问题」（服务页同一刻说服务都正常），说是哪条调用
func TestMapInsight_DatabaseTroubleIsAboutCalls(t *testing.T) {
	g := mapInsight(&model.ServiceMapView{
		Nodes: []model.ServiceMapNode{
			{ID: "shop/checkout", Kind: "service", Name: "checkout", Namespace: "shop", Status: stOK},
			{ID: "postgresql:orders", Kind: "database", Name: "postgresql:orders", Status: model.ViewStatus{Tone: model.ToneCrit, Code: model.ServiceSlow}},
		},
		Edges: []model.ServiceMapEdge{{Source: "shop/checkout", Target: "postgresql:orders", RPS: 5, Tone: model.ToneCrit}},
	})
	if g.Headline.Code != phrases.CodeMapCallsFailing || g.Tone != model.ToneCrit || g.Headline.Params["target"] != "postgresql:orders" {
		t.Errorf("%s %+v", g.Tone, g.Headline)
	}
}

// 图上有受波及（黄色）的方块时，不说「都正常」：服务页同一刻把它算在不正常里
func TestMapInsight_AffectedIsNotAllFine(t *testing.T) {
	g := mapInsight(&model.ServiceMapView{
		Nodes: []model.ServiceMapNode{
			{ID: "shop/web", Kind: "service", Name: "web", Namespace: "shop", Status: model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceAffected}},
			{ID: "shop/checkout", Kind: "service", Name: "checkout", Namespace: "shop", Status: stOK},
		},
		Edges: []model.ServiceMapEdge{{Source: "shop/web", Target: "shop/checkout", RPS: 5, Tone: model.ToneOK}},
	})
	if g.Headline.Code != phrases.CodeMapAffected || g.Tone != model.ToneWarn || g.Headline.Params["count"] != 1 || g.Headline.Params["first"] != "web" {
		t.Errorf("%s %+v", g.Tone, g.Headline)
	}
}

func TestServicesAndMapInsight_NoData(t *testing.T) {
	if got := servicesInsight(&model.ServiceListView{Items: []model.ServiceRow{}}); got.Headline.Code != phrases.CodeServicesNone || got.Tone != model.ToneUnknown {
		t.Errorf("没有链路数据时不说「都正常」：%+v", got)
	}
	if got := mapInsight(&model.ServiceMapView{}); got.Headline.Code != phrases.CodeMapNone || got.Tone != model.ToneUnknown {
		t.Errorf("没有拓扑时不说「都正常」：%+v", got)
	}
}

// 有进行中的事件时，服务列表与依赖图的结论句点出源头，按钮先到事件
func TestServicesAndMapInsight_IncidentRoot(t *testing.T) {
	calm := servicesInsight(&model.ServiceListView{Items: []model.ServiceRow{
		{Name: "gateway-dev", Namespace: "shop", RPS: 9, Status: stOK, IncidentID: "inc-1"}, {Name: "auth", Status: stOK},
	}})
	if calm.Headline.Code != phrases.CodeServicesRoot || calm.Headline.Params["name"] != "gateway-dev" || calm.Tone != model.ToneWarn {
		t.Errorf("状态都正常、但有进行中事件：标题点出源头：%+v %s", calm.Headline, calm.Tone)
	}
	if len(calm.Actions) == 0 || calm.Actions[0].Code != phrases.ActionViewIncident || calm.Actions[0].Target.Ref != "inc-1" {
		t.Errorf("按钮先到事件：%+v", calm.Actions)
	}
	bad := servicesInsight(&model.ServiceListView{Items: []model.ServiceRow{
		{Name: "checkout", Status: stSlow}, {Name: "gateway-dev", Status: stOK, IncidentID: "inc-2"},
	}})
	if bad.Headline.Code != phrases.CodeServicesUnhealthy || len(bad.Detail) == 0 || bad.Detail[0].Code != phrases.CodeServicesRoot || bad.Detail[0].Params["name"] != "gateway-dev" {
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
	if g.Headline.Code != phrases.CodeMapRoot || g.Headline.Params["name"] != "user-dev" || g.Tone != model.ToneWarn {
		t.Errorf("依赖图点出源头：%+v", g.Headline)
	}
	if len(g.Detail) == 0 || g.Detail[0].Code != phrases.CodeMapRootPath || g.Detail[0].Params["source"] != "gateway-dev" || g.Detail[0].Params["target"] != "user-dev" || g.Detail[0].Params["pct"] != 64.0 {
		t.Errorf("出事路径上时间花在哪一段：%+v", g.Detail)
	}
	if len(g.Actions) == 0 || g.Actions[0].Code != phrases.ActionViewIncident || g.Actions[0].Target.Ref != "inc-3" {
		t.Errorf("按钮先到事件：%+v", g.Actions)
	}
}

// 服务详情：比平时慢几倍（引擎判出 P99 异常、且到平时的 1.5 倍以上）；自己的 CPU 与内存（顶着上限时总说，变慢或受波及时说没顶着）
func TestServiceInsight_UsualAndUsage(t *testing.T) {
	codesOf := func(in *model.Insight) []string {
		out := []string{in.Headline.Code}
		for _, p := range in.Detail {
			out = append(out, p.Code)
		}
		return out
	}
	top := func(pod string, pct float64) *model.ServiceUsageTop {
		return &model.ServiceUsageTop{Pod: pod, Pct: pct}
	}

	slow := serviceInsight(&model.ServiceDetailView{
		Service:  model.ServiceRow{Traced: true, P95Ms: 1820, Status: stSlow, Pods: &model.ServicePods{Ready: 3, Total: 3}},
		Callees:  []model.ServiceCall{{Name: "inventory-db", TimeSharePct: 92}},
		Abnormal: []model.ServiceAbnormalMetric{{Metric: "apm_error_rate", Unit: "pct", Current: 3.4, Baseline: 0.04}, {Metric: "apm_p99_latency", Unit: "ms", Current: 2400, Baseline: 380}},
		Usage:    model.ServiceUsage{CPU: top("checkout-0", 34), Memory: top("checkout-1", 48), TightPct: 95},
	})

	if got := codesOf(slow); len(got) != 4 || got[1] != phrases.CodeServiceVsUsual || got[2] != phrases.CodeServiceTimeIn || got[3] != phrases.CodeServiceUsageOK {
		t.Fatalf("变慢：几倍、时间花在哪、自己的资源：%v", got)
	}
	if p := slow.Detail[0].Params; p["times"] != 6.3 || p["usualMs"] != 380.0 {
		t.Errorf("P99 是平时的几倍（一位小数）：%v", p)
	}
	if p := slow.Detail[2].Params; p["cpuPct"] != 34.0 || p["memoryPct"] != 48.0 {
		t.Errorf("没顶着上限时两项的最高占比：%v", p)
	}

	tight := serviceInsight(&model.ServiceDetailView{
		Service: model.ServiceRow{Traced: true, P95Ms: 286, Status: stOK, Pods: &model.ServicePods{Ready: 3, Total: 3}},
		Usage:   model.ServiceUsage{Memory: top("checkout-1", 97.7), TightPct: 95},
	})

	if got := codesOf(tight); len(got) != 2 || got[1] != phrases.CodeServiceMemoryTight || tight.Tone != model.ToneWarn || tight.Detail[0].Params["pod"] != "checkout-1" {
		t.Errorf("内存顶着上限：正常时也说，语气是注意：%v %s %+v", got, tight.Tone, tight.Detail)
	}

	onlyMem := serviceInsight(&model.ServiceDetailView{
		Service: model.ServiceRow{Traced: true, P95Ms: 900, Status: stAff, Pods: &model.ServicePods{Ready: 3, Total: 3}},
		Usage:   model.ServiceUsage{Memory: top("checkout-1", 40), TightPct: 95},
	})

	if got := codesOf(onlyMem); len(got) != 2 || got[1] != phrases.CodeServiceMemoryOK {
		t.Errorf("只有内存能判（没写 CPU 上限）：%v", got)
	}

	calm := serviceInsight(&model.ServiceDetailView{
		Service:  model.ServiceRow{Traced: true, P95Ms: 286, Status: stOK, Pods: &model.ServicePods{Ready: 3, Total: 3}},
		Abnormal: []model.ServiceAbnormalMetric{{Metric: "apm_p99_latency", Unit: "ms", Current: 420, Baseline: 380}},
		Usage:    model.ServiceUsage{CPU: top("checkout-0", 30), Memory: top("checkout-1", 40), TightPct: 95},
	})

	if got := codesOf(calm); len(got) != 1 {
		t.Errorf("正常时不说没顶着上限；不到平时 1.5 倍不说几倍：%v", got)
	}
}
