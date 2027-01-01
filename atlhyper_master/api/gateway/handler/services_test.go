package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

type fakeServiceList struct {
	out    *model.ServiceListView
	detail *model.ServiceDetailView
	graph  *model.ServiceMapView
	// directory 见过的服务
	directory *model.ServiceDirectoryView
	traced    *model.ServiceNameRef // 名字认成链路里的哪一个；nil = 原样
}

// slowerAfterRelease 一次发布之后变慢了、还没好
func slowerAfterRelease() *model.ReleaseOutcome {
	before, usual := 52.0, 400.0
	return &model.ReleaseOutcome{Namespace: "shop", Name: "checkout", Environment: "prod", At: "2026-11-30T05:00:00Z", State: model.ReleaseStillWorse,
		Worse: []model.ReleaseWorseMetric{{Kind: model.ReleaseWorseSlower, Metric: "p95Ms", Before: &before, After: 193, Usual: &usual, Minutes: 30}}, Switching: &model.ReleaseSwitching{Minutes: 4, Requests: 80, Failed: 12}}
}

func (f fakeServiceList) GetServiceDirectory(context.Context, string) (*model.ServiceDirectoryView, error) {
	return f.directory, nil
}

func (f fakeServiceList) GetServiceMap(context.Context, string, *model.APMWindow) (*model.ServiceMapView, error) {
	return f.graph, nil
}

func (f fakeServiceList) ListServiceRows(context.Context, string, *model.APMWindow, apm.ServiceScope) (*model.ServiceListView, error) {
	return f.out, nil
}

func (f fakeServiceList) TracedServiceNamed(_ context.Context, _, ns, name string, env *string) (string, string, *string, error) {
	if f.traced != nil {
		return f.traced.Namespace, f.traced.Name, env, nil
	}
	return ns, name, env, nil
}

func (f fakeServiceList) GetServiceDetail(_ context.Context, _, ns, name string, _ *model.APMWindow, _ *string) (*model.ServiceDetailView, error) {
	if f.detail == nil || f.detail.Service.Namespace != ns || f.detail.Service.Name != name {
		return nil, nil
	}
	return f.detail, nil
}

func TestServices_Responses(t *testing.T) {
	ok := &model.ServiceListView{
		Apps: []model.ServiceApp{{App: "shop", EnvGroup: "production", Environments: []string{"prod"}, Namespaces: []string{"shop"}, Tone: model.ToneWarn, Troubled: 1,
			Total: &model.ServiceAppTotal{RPS: 12.5, ErrorPct: 0.4, P95Ms: 80, Entries: []string{"checkout"}, Series: []float64{1, 2}}, Services: []model.ServiceRow{{Outside: &model.ServiceOutside{Machines: []string{"docker-01"}}, Release: slowerAfterRelease(), Name: "checkout", Namespace: "shop", Traced: true, RPS: 12.5, ErrorPct: 0.4, P50Ms: 20, P95Ms: 80, P99Ms: 120,
				Pods:   &model.ServicePods{Ready: 2, Total: 3},
				K8s:    &model.ServiceK8sRef{Namespace: "shop-dev", Kind: "Deployment", Workload: "checkout", Basis: "pod"},
				Series: model.ServiceSeries{RPS: []float64{1, 2}, P95Ms: []float64{70, 80}},
				Status: model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceAffected}, AlsoServices: []string{}}}},
			{Singles: true, Environments: []string{""}, Namespaces: []string{"ops"}, Tone: model.ToneUnknown, Unknown: 1, Services: []model.ServiceRow{{Name: "batch", Namespace: "ops", Traced: true, Sampling: &model.TraceSampling{Percent: 10, Scaled: true}, Series: model.ServiceSeries{RPS: []float64{}, P95Ms: []float64{}}, Status: model.ViewStatus{Tone: model.ToneUnknown, Code: model.ServiceUnknown}, AlsoServices: []string{}}}}},
		Untraced: []model.ServiceRow{{Release: slowerAfterRelease(), Name: "controller", Namespace: "ops", Pods: &model.ServicePods{Ready: 1, Total: 1},
			K8s:    &model.ServiceK8sRef{Namespace: "ops", Kind: "Deployment", Workload: "controller", Basis: "name"},
			Series: model.ServiceSeries{RPS: []float64{}, P95Ms: []float64{}}, Status: model.ViewStatus{Tone: model.ToneUnknown, Code: model.ServiceUnknown}, AlsoServices: []string{"controller-metrics"}}},
		Facets: model.ServiceFacets{Namespaces: []model.NamespaceFacet{{Name: "shop", Count: 1}, {Name: "ops", Count: 1}},
			Environments: []model.EnvironmentFacet{{Name: "dev", Count: 1}, {Name: "", Count: 1}}},
	}
	for name, c := range map[string]struct {
		query string
		out   *model.ServiceListView
		code  int
	}{
		"成功":           {"cluster_id=c1", ok, http.StatusOK},
		"缺 cluster_id": {"", ok, http.StatusBadRequest},
		"还没有链路数据":      {"cluster_id=c1", nil, http.StatusNotFound},
	} {
		rec := httptest.NewRecorder()
		NewServicesHandler(fakeServiceList{out: c.out}, nil).List(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/services?"+c.query, nil))
		if rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
		if c.code == http.StatusOK {
			// 没有链路的服务说不上采样
			contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/services", http.StatusOK, rec.Body.Bytes(), "untraced[].sampling.percent", "untraced[].sampling.scaled", "untraced[].outside.machines")
		}
	}
}

type unreadServices struct{ fakeServiceList }

func (unreadServices) ListServiceRows(context.Context, string, *model.APMWindow, apm.ServiceScope) (*model.ServiceListView, error) {
	return nil, model.ErrSnapshotNotReady
}
func (unreadServices) GetServiceDetail(context.Context, string, string, string, *model.APMWindow, *string) (*model.ServiceDetailView, error) {
	return nil, model.ErrSnapshotNotReady
}
func (unreadServices) GetServiceMap(context.Context, string, *model.APMWindow) (*model.ServiceMapView, error) {
	return nil, model.ErrSnapshotNotReady
}

// 存储还没就绪、没查到：404 no_snapshot（页面说还没有数据），不是 500，也不是「没有这个服务」
func TestServices_StoreNotReady(t *testing.T) {
	h := NewServicesHandler(unreadServices{}, nil)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/observe/services", h.List)
	mux.HandleFunc("GET /api/v2/observe/services/map", h.Map)
	mux.HandleFunc("GET /api/v2/observe/services/{namespace}/{name}", h.Detail)
	for _, path := range []string{"/api/v2/observe/services", "/api/v2/observe/services/map", "/api/v2/observe/services/shop/checkout"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path+"?cluster_id=c1", nil))
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), string(CodeNoSnapshot)) {
			t.Errorf("%s：%d %s", path, rec.Code, rec.Body)
		}
	}
}

func TestServiceDetail_Responses(t *testing.T) {
	d := &model.ServiceDetailView{
		ViaK8sService: &model.ServiceNameRef{Namespace: "shop-dev", Name: "checkout-api"},
		SeenInTraces:  true,
		Environments:  []model.ServiceEnvironment{{Name: "dev", Current: true}},
		LatencyTarget: &model.ServiceLatencyTarget{Host: "shop.example.com", P95Ms: 300},
		Abnormal:      []model.ServiceAbnormalMetric{{Metric: "apm_error_rate", Unit: "pct", Current: 5, Baseline: 0.1}},
		Ranges:        []model.ServiceMetricRange{{Metric: "apm_error_rate", Unit: "pct", Baseline: 0.1, Low: 0, High: 0.4, Samples: 500, LearnAfter: 100}},
		Release:       slowerAfterRelease(),
		Service:       model.ServiceRow{Outside: &model.ServiceOutside{Machines: []string{"docker-01"}}, Release: slowerAfterRelease(), Sampling: &model.TraceSampling{Percent: 25}, Name: "checkout", Namespace: "shop", Pods: &model.ServicePods{Ready: 3, Total: 3}, K8s: &model.ServiceK8sRef{Namespace: "shop", Kind: "StatefulSet", Workload: "checkout", Basis: "workload"}, Series: model.ServiceSeries{RPS: []float64{}, P95Ms: []float64{}}, Status: model.ViewStatus{Tone: model.ToneOK, Code: model.ServiceOK}, AlsoServices: []string{}},
		Workload: &model.ServiceWorkload{Kind: "deployment", Name: "checkout", Ready: 3, Desired: 3,
			Containers: []model.ServiceContainerSpec{{Name: "app", Image: "app:v1", CPURequest: "200m", MemoryLimit: "512Mi", Envs: []model.DetailEnv{{Name: "MODE", Value: "prod"}, {Name: "PASS", ValueFrom: "secret:db"}, {Name: "OWN", Withheld: true}}, EnvFromSecrets: []string{"checkout-secret"}}}, ConfigMaps: []string{"checkout-config"}, EnvCount: 6},
		Series: model.ServiceDetailSeries{At: []string{"2026-12-01T00:00:00Z"}, RPS: []float64{1}, ErrorPct: []float64{0}, P50Ms: []float64{10}, P95Ms: []float64{20}, P99Ms: []float64{30},
			RPSBand:   &model.ServiceMetricRange{Metric: "apm_rps", Unit: "rps", Baseline: 3, Low: 1, High: 5, Samples: 500, LearnAfter: 100},
			ErrorBand: &model.ServiceMetricRange{Metric: "apm_error_rate", Unit: "pct", High: 0.4, Learning: true, Samples: 20, LearnAfter: 100},
			P99Band:   &model.ServiceMetricRange{Metric: "apm_p99_latency", Unit: "ms", Baseline: 30, Low: 20, High: 40, Samples: 500, LearnAfter: 100}},
		Usage:             model.ServiceUsage{CPU: &model.ServiceUsageTop{Pod: "checkout-0", Pct: 20}, Memory: &model.ServiceUsageTop{Pod: "checkout-1", Pct: 97.7}, TightPct: 95},
		Operations:        []model.ServiceOperation{{Name: "POST /checkout", RPS: 3, P95Ms: 410}},
		FailingOperations: []model.ServiceOperation{{Name: "POST /checkout", Requests: 900, Failed: 4, RPS: 3, ErrorPct: 0.44, P95Ms: 410}},
		Callers: []model.ServiceCall{{Name: "gateway", Namespace: "shop", Type: "service", RPS: 3, ErrorPct: 30, P95Ms: 10004, Basis: model.CallBasisCaller, Middleware: []model.MiddlewareRef{{ID: "x"}}, // 与 callees 同一个结构，服务一侧实际不带

			CalleeCalls: int64Ptr(98), CalleeErrorPct: fptr(0), CalleeP95Ms: fptr(27.1), Mismatch: model.CallMismatchResponseLost}},
		EntryHosts:        []string{"shop.example.com"},
		Callees:           []model.ServiceCall{{Name: "postgresql:inventory", Type: "database", RPS: 9, AvgMs: 4, TimeSharePct: 38, Basis: model.CallBasisCaller, Middleware: []model.MiddlewareRef{{ID: "postgresql/shop/inventory", Kind: "postgresql", Namespace: "shop", Name: "inventory"}}}},
		CalleesUnresolved: model.ServiceCallsUnresolved{Peers: 2, Calls: 40, ErrorPct: 7.5},
		Events: []model.EventLog{{ClusterID: "c1", Category: "Warning", EventTime: "2026-12-01T00:00:00Z", Kind: "Pod", Message: "Readiness probe failed",
			Name: "checkout-1", Namespace: "shop", Node: "node-a", Source: "kubelet", Count: 3, Reason: "Unhealthy", Severity: model.EventSeverityWarning, Time: "2026-12-01T00:00:00Z"}},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/observe/services/{namespace}/{name}", NewServicesHandler(fakeServiceList{detail: d}, nil).Detail)
	for name, c := range map[string]struct {
		path string
		code int
	}{
		"成功":           {"/api/v2/observe/services/shop/checkout?cluster_id=c1", http.StatusOK},
		"缺 cluster_id": {"/api/v2/observe/services/shop/checkout", http.StatusBadRequest},
		"没有这个服务":       {"/api/v2/observe/services/shop/nope?cluster_id=c1", http.StatusNotFound},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, c.path, nil))
		if rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
		if c.code == http.StatusOK {
			// valueHidden 只在没有 workload.env.read 时由中间件加上
			contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/services/{namespace}/{name}", http.StatusOK, rec.Body.Bytes(), "workload.containers[].envs[].valueHidden")
		}
	}
}

func TestServiceMap_Responses(t *testing.T) {
	rps := 10.0
	g := &model.ServiceMapView{
		Nodes: []model.ServiceMapNode{
			{Outside: &model.ServiceOutside{Machines: []string{"docker-01"}}, ID: "entry:shop.example.com", Kind: "entry", Tier: model.MapTierEntry, Name: "shop.example.com", Status: model.ViewStatus{Tone: model.ToneUnknown, Code: model.ServiceUnknown}, NodeNames: []string{}},
			{ID: "shop/gateway", Kind: "service", Tier: model.MapTierEdge, Name: "gateway", Namespace: "shop", RPS: 10, ErrorPct: 0.1, P95Ms: 80, Status: model.ViewStatus{Tone: model.ToneOK, Code: model.ServiceOK}, NodeNames: []string{"worker-1"},
				Identity: &model.ServiceIdentityView{Namespace: "shop", Name: "gateway", App: "shop", Short: "gateway", Initial: "G", Color: 1, EnvGroup: "production"}},
			{ID: "h2:0a1b2c3d-0000-4000-8000-000000000001", Kind: "database", Tier: model.MapTierData, Name: "h2:0a1b2c3d-0000-4000-8000-000000000001", Status: model.ViewStatus{Tone: model.ToneOK, Code: model.ServiceOK}, NodeNames: []string{},
				RandomDatabase: &model.RandomDatabase{System: "h2", Short: "0a1b2c3d"}, Middleware: []model.MiddlewareRef{{ID: "postgresql/shop/inventory", Kind: "postgresql", Namespace: "shop", Name: "inventory"}}},
		},
		Edges: []model.ServiceMapEdge{{Source: "entry:shop.example.com", Target: "shop/gateway", RPS: 10, TimeSharePct: 0, Tone: model.ToneOK}},
		Hosts: []model.ServiceMapHost{{Node: "worker-1", ServiceIDs: []string{"shop/gateway"}}},
		Boxes: []model.ServiceMapBox{{ID: "shop@production", Title: "shop", EnvGroup: "production", Environments: []string{"prod"}, Tone: model.ToneOK, RPS: 10, Columns: 2,
			Tiles: []model.ServiceMapTile{{Key: "entry:shop.example.com", NodeID: "entry:shop.example.com"}, {Key: "shop/gateway", NodeID: "shop/gateway", Column: 1, RPS: &rps}},
			Links: []model.ServiceMapBoxed{{Source: "entry:shop.example.com", Target: "shop/gateway", RPS: &rps}}}},
	}
	for name, c := range map[string]struct {
		query string
		g     *model.ServiceMapView
		code  int
	}{
		"成功":           {"cluster_id=c1", g, http.StatusOK},
		"缺 cluster_id": {"", g, http.StatusBadRequest},
		"还没有拓扑":        {"cluster_id=c1", nil, http.StatusNotFound},
	} {
		rec := httptest.NewRecorder()
		NewServicesHandler(fakeServiceList{graph: c.g}, nil).Map(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/services/map?"+c.query, nil))
		if rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
		if c.code == http.StatusOK {
			contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/services/map", http.StatusOK, rec.Body.Bytes())
		}
	}
}

type windowList struct {
	fakeServiceList
	got *model.APMWindow
}

func (f *windowList) ListServiceRows(_ context.Context, _ string, win *model.APMWindow, _ apm.ServiceScope) (*model.ServiceListView, error) {
	f.got = win
	return &model.ServiceListView{Items: []model.ServiceRow{}}, nil
}

type fakeWindow struct {
	win *model.APMWindow
	err error
}

func (f fakeWindow) FetchAPMWindow(*http.Request, string, APMRequest) (*model.APMWindow, error) {
	return f.win, f.err
}

// 顶栏选了别的时间窗：按窗口查到的统计交给服务层；查询失败按类别写出（不给原文）
func TestServicesList_FollowsWindow(t *testing.T) {
	svc := &windowList{}
	win := &model.APMWindow{}
	rec := httptest.NewRecorder()
	NewServicesHandler(svc, fakeWindow{win: win}).List(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/services?cluster_id=c1&time_range=6h", nil))
	if rec.Code != http.StatusOK || svc.got != win {
		t.Errorf("%d %v", rec.Code, svc.got)
	}
	rec = httptest.NewRecorder()
	NewServicesHandler(svc, fakeWindow{err: &WindowError{Status: http.StatusGatewayTimeout, Code: "upstream_timeout", Message: "等待 Agent 结果超时"}}).List(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/services?cluster_id=c1&time_range=6h", nil))
	if rec.Code != http.StatusGatewayTimeout || !strings.Contains(rec.Body.String(), `"code":"upstream_timeout"`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func int64Ptr(v int64) *int64 { return &v }

// env 参数：不带 = 全部环境（nil）；带空值 = 未标环境；超长不认
func TestEnvParam(t *testing.T) {
	get := func(q string) (*string, bool) {
		return envParam(httptest.NewRequest(http.MethodGet, "/api/v2/observe/services?cluster_id=c1"+q, nil))
	}
	if env, ok := get(""); env != nil || !ok {
		t.Errorf("不带：%v %v", env, ok)
	}
	if env, ok := get("&env="); env == nil || *env != "" || !ok {
		t.Errorf("带空值：%v %v", env, ok)
	}
	if env, ok := get("&env=prod"); env == nil || *env != "prod" || !ok {
		t.Errorf("带值：%v %v", env, ok)
	}
	if _, ok := get("&env=" + strings.Repeat("x", maxEnvParamLen+1)); ok {
		t.Error("超长应当不认")
	}
}

type recordedWindow struct{ want APMRequest }

func (f *recordedWindow) FetchAPMWindow(_ *http.Request, _ string, want APMRequest) (*model.APMWindow, error) {
	f.want = want
	return &model.APMWindow{}, nil
}

// 按 K8s Service 名打开详情：曲线按链路里的名字查，不拿 K8s 名去查出一条空的
func TestServiceDetail_SeriesByTracedName(t *testing.T) {
	win := &recordedWindow{}
	h := NewServicesHandler(fakeServiceList{detail: &model.ServiceDetailView{}, traced: &model.ServiceNameRef{Namespace: "shop", Name: "gateway-dev"}}, win)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/observe/services/{namespace}/{name}", h.Detail)
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v2/observe/services/edge/gateway?cluster_id=c1", nil))
	if win.want.Service != "gateway-dev" || win.want.Namespace != "shop" {
		t.Errorf("曲线按链路里的名字查：%+v", win.want)
	}
}

func TestServicesHandler_Directory(t *testing.T) {
	seen := &model.ServiceDirectoryView{Production: "production",
		Services:     []model.ServiceIdentityView{{Namespace: "shop", Name: "shop-checkout", Environment: "prod", App: "shop", Short: "checkout", Initial: "C", Color: 1, EnvGroup: "production"}},
		Environments: []model.EnvironmentGroupView{{Group: "production", Names: []string{"prod"}, Services: 1, OpenIncidents: 2}}}
	for name, c := range map[string]struct {
		query string
		out   *model.ServiceDirectoryView
		code  int
	}{
		"成功":           {"cluster_id=c1", seen, http.StatusOK},
		"缺 cluster_id": {"", seen, http.StatusBadRequest},
		"还没有快照":        {"cluster_id=c1", nil, http.StatusNotFound},
	} {
		rec := httptest.NewRecorder()
		NewServicesHandler(fakeServiceList{directory: c.out}, nil).Directory(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/services/directory?"+c.query, nil))
		if rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
		contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/services/directory", c.code, rec.Body.Bytes())
	}
}

func TestEnvGroupParam(t *testing.T) {
	for query, want := range map[string]int{"": http.StatusOK, "&env_group=production": http.StatusOK, "&env_group=prod": http.StatusBadRequest, "&env_group=Dev": http.StatusBadRequest} {
		rec := httptest.NewRecorder()
		NewServicesHandler(fakeServiceList{out: &model.ServiceListView{}}, nil).List(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/services?cluster_id=c1"+query, nil))
		if rec.Code != want {
			t.Errorf("%q：%d，want %d", query, rec.Code, want)
		}
	}
}
