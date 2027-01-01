package infra

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/handler/handlertest"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/capacity"
	"AtlHyper/atlhyper_master/intake/agentquery"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/command"
)

type fakeCapacity struct {
	key       string
	refreshed string
	wl        model.CapacityWorkload
	actor     string
	err       error
	// unavailable 「申请的和实际用的」带上「建议暂不可用」
	unavailable *model.RightsizingUnavailable
}

func capacityItem() model.CapacityForecast {
	return model.CapacityForecast{Key: "volume:data:db", Kind: model.CapacityKindVolume, Subject: model.CapacitySubject{Namespace: "data", Name: "db"},
		CapacityBytes: 20 << 30, UsedBytes: 15 << 30, NowPct: 78, FullPct: 100, WeeklyGrowthPct: handlertest.Fptr(8.9), Days: 30,
		Eta: model.CapacityEta{State: model.CapacityEtaDays, Days: handlertest.Fptr(17.3), Earliest: "2026-12-15", Latest: "2026-12-21"}, Tone: "warn",
		NowSource: model.CapacityNowDailyMax, Jumps: []model.CapacityJump{{Day: "2026-11-20", DeltaPct: -12.5, Live: false}}}
}

func (f *fakeCapacity) Forecasts(context.Context, string) (*model.CapacityForecastList, error) {
	disk := model.CapacityForecast{Key: "node_disk:node-06", Kind: model.CapacityKindNodeDisk, Subject: model.CapacitySubject{Name: "node-06"}, Mount: "/", DiskVolumes: []string{"data/db"},
		CapacityBytes: 487900000000, UsedBytes: 122700000000, NowPct: 25.2, FullPct: 90, WeeklyGrowthPct: handlertest.Fptr(9.2), Days: 8,
		Eta:       model.CapacityEta{State: model.CapacityEtaDays, Days: handlertest.Fptr(49.5), Earliest: "2027-01-14", Latest: "2027-02-06"},
		NowSource: model.CapacityNowLive, Jumps: []model.CapacityJump{{Day: "2026-11-28", DeltaPct: 37.4}}}
	return &model.CapacityForecastList{Items: []model.CapacityForecast{capacityItem(), disk}, ComputedAt: "2026-12-01T10:00:00Z", DataDays: 30, Params: model.DefaultCapacityParams(),
		NearLimit: model.CapacityNearLimit{Total: 1, Percent: 95, Hours: 3, Items: []aiops.MemoryNearLimit{{Type: "deployment", Namespace: "shop", Name: "web", Pod: "web-1", Container: "app", Pods: 1, LimitBytes: 1 << 30, NowBytes: 1<<30 - 31<<20, LeftBytes: 31 << 20, UsedPct: 97, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}}},
		Summary: model.CapacitySummary{First: &model.CapacityFirst{Key: "volume:data:db", Days: 17.3}, RequestedPct: handlertest.Fptr(71), RequestedBytes: 136 << 30, AllocatableBytes: 192 << 30,
			OverRequested:  model.CapacityOverRequested{Bytes: 5 << 30, Services: 3},
			UnderRequested: model.CapacityUnderRequested{Count: 1, Items: model.ListedWorkloads([]model.CapacityWorkload{{Kind: "StatefulSet", Namespace: "data", Name: "db"}})}}}, f.err
}

func (f *fakeCapacity) ForecastDetail(_ context.Context, _, key string) (*model.CapacityForecastDetail, error) {
	f.key = key
	if f.err != nil {
		return nil, f.err
	}
	from := contract.FixedTime
	return &model.CapacityForecastDetail{Item: capacityItem(), Earlier: &model.CapacityEarlier{Points: []model.CapacityPoint{{Day: "2026-10-01", Value: 60}}, DataFrom: &from}, History: []model.CapacityPoint{{Day: "2026-12-01", Value: 78}},
		Projection: []model.CapacityProjectionPoint{{Day: "2026-12-02", Value: 79.3, Low: 78.9, High: 79.8}}, FullAt: "2026-12-18", AlertLine: 85, ComputedAt: "2026-12-01T10:00:00Z"}, nil
}

func (f *fakeCapacity) Rightsizing(context.Context, string) (*model.CapacityRightsizing, error) {
	use := model.ResourceUse{Request: handlertest.Fptr(1 << 30), Limit: handlertest.Fptr(1 << 30), P95: handlertest.Fptr(310 << 20), Max: handlertest.Fptr(320 << 20), Verdict: model.RightsizeOver}
	return &model.CapacityRightsizing{ComputedAt: "2026-12-01T10:00:00Z", Params: model.DefaultCapacityParams(), Rest: model.RightsizingRest{Fine: 29, NoData: 2},
		Items: []model.RightsizingItem{{Workload: model.CapacityWorkload{Kind: "Deployment", Namespace: "shop", Name: "catalog"}, Pods: 3, Verdict: model.RightsizeOver, Planable: true, PlanOpen: true, DataHours: 168,
			Containers: []model.RightsizingContainer{{Name: "app", CPU: use, Memory: use}},
			Suggestion: &model.RightsizingSuggestion{Code: model.SuggestLowerRequest, Container: "app", Resource: "memory", From: handlertest.Fptr(1 << 30), To: 448 << 20, Savings: 1.6e9}},
			// 看着多了、证明不了中间一直有读数：不给调低的建议，只给估算
			{Workload: model.CapacityWorkload{Kind: "Deployment", Namespace: "shop", Name: "search"}, Pods: 2, Verdict: model.RightsizeOver, Planable: false, DataHours: 120,
				Containers: []model.RightsizingContainer{{Name: "app", CPU: use, Memory: use}},
				LowerHeld: &model.RightsizingHeld{Container: "app", Resource: "memory", Reason: model.RightsizingHeldReplica, UncoveredPods: 1, Pods: 2, NeedPct: 95,
					Estimate: &model.RightsizingSuggestion{Code: model.SuggestLowerRequest, Container: "app", Resource: "memory", From: handlertest.Fptr(1 << 30), To: 448 << 20, Savings: 1.2e9}}}},
		Plans: []model.ActionPlan{*handlertest.FullPlan()}, SuggestionsUnavailable: f.unavailable}, f.err
}

func (f *fakeCapacity) RefreshForecast(_ context.Context, _, key string) (*model.CapacityForecastDetail, error) {
	f.refreshed = key
	if f.err != nil {
		return nil, f.err
	}
	return f.ForecastDetail(context.Background(), "", key)
}

func (f *fakeCapacity) ProposePlan(_ context.Context, _ string, w model.CapacityWorkload, actor string) (*model.ActionPlan, error) {
	f.wl, f.actor = w, actor
	if f.err != nil {
		return nil, f.err
	}
	return handlertest.FullPlan(), nil
}

func TestCapacity_Responses(t *testing.T) {
	level := middleware.RoleAdmin
	serve := func(svc capacity.Capacity, method, path string) *httptest.ResponseRecorder {
		h := NewCapacityHandler(svc)
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v2/capacity/forecasts", h.Forecasts)
		mux.HandleFunc("GET /api/v2/capacity/forecasts/{key}", h.ForecastDetail)
		mux.HandleFunc("GET /api/v2/capacity/rightsizing", h.Rightsizing)
		mux.HandleFunc("POST /api/v2/capacity/rightsizing/{namespace}/{kind}/{name}/plan", h.ProposePlan)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(""))
		mux.ServeHTTP(rec, req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: level})))
		return rec
	}
	f := &fakeCapacity{}
	for _, c := range []struct{ method, path, spec string }{
		{http.MethodGet, "/api/v2/capacity/forecasts?cluster_id=c1", "/api/v2/capacity/forecasts"},
		{http.MethodGet, "/api/v2/capacity/forecasts/volume:data:db?cluster_id=c1", "/api/v2/capacity/forecasts/{key}"},
		{http.MethodGet, "/api/v2/capacity/rightsizing?cluster_id=c1", "/api/v2/capacity/rightsizing"},
	} {
		rec := serve(f, c.method, c.path)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s：%d %s", c.path, rec.Code, rec.Body)
		}
		absent := handlertest.CaptureOnly("plans[].", true) // 容量页的方案不是抓剖析
		if c.spec == "/api/v2/capacity/rightsizing" {
			absent = append(absent, "suggestionsUnavailable.code", "suggestionsUnavailable.validUntil") // 可用时为 null，下面另测
		}
		if c.spec == "/api/v2/capacity/forecasts/{key}" {
			absent = append(absent, "item.diskVolumes") // 只有列表里才看得出哪几个卷在同一块盘上
		}
		contract.AssertResponse(t, c.method, c.spec, http.StatusOK, rec.Body.Bytes(), absent...)
	}
	stale := &fakeCapacity{unavailable: &model.RightsizingUnavailable{Code: model.RightsizingExpired, ValidUntil: "2026-12-01T16:00:00Z"}}
	if rec := serve(stale, http.MethodGet, "/api/v2/capacity/rightsizing?cluster_id=c1"); rec.Code != http.StatusOK {
		t.Fatalf("建议暂不可用：%d %s", rec.Code, rec.Body)
	} else {
		contract.AssertResponse(t, http.MethodGet, "/api/v2/capacity/rightsizing", http.StatusOK, rec.Body.Bytes(), handlertest.CaptureOnly("plans[].", true)...)
	}
	// 表 0 级可看，附带的方案要 1 级（与 /plans 同一条）
	level = middleware.RoleMember
	var guest struct {
		Plans []json.RawMessage
		Items []struct{ PlanOpen bool }
	}
	if rec := serve(f, http.MethodGet, "/api/v2/capacity/rightsizing?cluster_id=c1"); rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &guest) != nil || guest.Plans == nil || len(guest.Plans) != 0 {
		t.Errorf("访客应拿到空的方案列表：%d %s", rec.Code, rec.Body)
	}
	if len(guest.Items) != 2 || guest.Items[0].PlanOpen {
		t.Errorf("访客看不到有没有进行中的方案：%+v", guest.Items)
	}
	level = middleware.RoleAdmin

	if f.key != "volume:data:db" {
		t.Errorf("key 原样交给服务：%q", f.key)
	}

	rec := serve(f, http.MethodPost, "/api/v2/capacity/rightsizing/shop/deployment/catalog/plan?cluster_id=c1")
	if rec.Code != http.StatusCreated || f.wl.Kind != "Deployment" || f.wl.Namespace != "shop" || f.wl.Name != "catalog" || f.actor != "unknown" {
		t.Fatalf("生成方案：%d %s %+v %q", rec.Code, rec.Body, f.wl, f.actor)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/capacity/rightsizing/{namespace}/{kind}/{name}/plan", http.StatusCreated, rec.Body.Bytes(), handlertest.CaptureOnly("", true)...)

	plan := "/api/v2/capacity/rightsizing/{namespace}/{kind}/{name}/plan"
	for _, c := range []struct {
		name, path string
		err        error
		code       int
	}{
		{"不认识的类型", "/api/v2/capacity/rightsizing/shop/job/x/plan?cluster_id=c1", nil, http.StatusBadRequest},
		{"缺 cluster_id", "/api/v2/capacity/rightsizing/shop/deployment/x/plan", nil, http.StatusBadRequest},
		{"没有建议", "/api/v2/capacity/rightsizing/shop/deployment/x/plan?cluster_id=c1", model.ErrCapacityNotFound, http.StatusNotFound},
		{"现在不能改", "/api/v2/capacity/rightsizing/data/statefulset/db/plan?cluster_id=c1", model.ErrCapacityNotPlanable, http.StatusBadRequest},
		{"建议已过时", "/api/v2/capacity/rightsizing/shop/deployment/catalog/plan?cluster_id=c1", model.ErrCapacityStale, http.StatusConflict},
		{"没有快照", "/api/v2/capacity/rightsizing/shop/deployment/catalog/plan?cluster_id=c1", fmt.Errorf("%w: boom", model.ErrCapacityNoSnapshot), http.StatusConflict},
		{"对象不在了", "/api/v2/capacity/rightsizing/shop/deployment/catalog/plan?cluster_id=c1", model.ErrCapacityTargetMissing, http.StatusConflict},
		{"调低只有估算", "/api/v2/capacity/rightsizing/shop/deployment/catalog/plan?cluster_id=c1", model.ErrCapacityLowerUnproven, http.StatusConflict},
	} {
		rec := serve(&fakeCapacity{err: c.err}, http.MethodPost, c.path)
		if rec.Code != c.code {
			t.Errorf("%s：期望 %d，实际 %d", c.name, c.code, rec.Code)
		}
		want := map[int]handler.ViewErrorCode{http.StatusConflict: map[error]handler.ViewErrorCode{model.ErrCapacityStale: handler.CodeSuggestionStale, model.ErrCapacityTargetMissing: handler.CodeTargetMissing, model.ErrCapacityLowerUnproven: handler.CodeLowerUnproven}[c.err]}[c.code]
		if errors.Is(c.err, model.ErrCapacityNoSnapshot) {
			want = handler.CodeNoSnapshot
		}
		var body handler.ViewError
		if want != "" && (json.Unmarshal(rec.Body.Bytes(), &body) != nil || body.Code != want || strings.Contains(body.Error, "boom")) {
			t.Errorf("%s：原因码 %q（不带底层的错误）：%s", c.name, want, rec.Body)
		}
		contract.AssertResponse(t, http.MethodPost, plan, c.code, rec.Body.Bytes())
	}
	rec = serve(&fakeCapacity{err: model.ErrCapacityNotFound}, http.MethodGet, "/api/v2/capacity/forecasts/volume:x:y?cluster_id=c1")
	if rec.Code != http.StatusNotFound {
		t.Errorf("没有这一项：%d", rec.Code)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/capacity/forecasts/{key}", http.StatusNotFound, rec.Body.Bytes())
	for _, p := range []string{"/api/v2/capacity/forecasts?cluster_id=c1", "/api/v2/capacity/rightsizing?cluster_id=c1"} {
		if rec := serve(nil, http.MethodGet, p); rec.Code != http.StatusNotFound {
			t.Errorf("没接上：%s %d", p, rec.Code)
		}
	}
}

// 手动重算一项：返回重算后的详情；Agent 那边的失败按类别给状态码与错误码（⛔ 不比较文案）
func TestCapacity_RefreshForecast(t *testing.T) {
	spec := "/api/v2/capacity/forecasts/{key}/refresh"
	serve := func(svc capacity.Capacity, path string) *httptest.ResponseRecorder {
		h := NewCapacityHandler(svc)
		mux := http.NewServeMux()
		mux.HandleFunc("POST "+spec, h.RefreshForecast)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(""))
		mux.ServeHTTP(rec, req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: middleware.RoleViewer})))
		return rec
	}
	f := &fakeCapacity{}
	rec := serve(f, "/api/v2/capacity/forecasts/volume:data:db/refresh?cluster_id=c1")
	if rec.Code != http.StatusOK || f.refreshed != "volume:data:db" {
		t.Fatalf("%d %s %q", rec.Code, rec.Body, f.refreshed)
	}
	contract.AssertResponse(t, http.MethodPost, spec, http.StatusOK, rec.Body.Bytes(), "item.diskVolumes")
	for _, c := range []struct {
		name, path string
		err        error
		code       int
	}{
		{"缺 cluster_id", "/api/v2/capacity/forecasts/volume:x:y/refresh", nil, http.StatusBadRequest},
		{"没有这一项", "/api/v2/capacity/forecasts/volume:x:y/refresh?cluster_id=c1", model.ErrCapacityNotFound, http.StatusNotFound},
		{"集群不在线", "/api/v2/capacity/forecasts/volume:x:y/refresh?cluster_id=c1", model.ErrClusterOffline, http.StatusServiceUnavailable},
		{"Agent 超时", "/api/v2/capacity/forecasts/volume:x:y/refresh?cluster_id=c1", &agentquery.AgentError{Code: command.CodeTimeout}, http.StatusGatewayTimeout},
		{"Agent 失败", "/api/v2/capacity/forecasts/volume:x:y/refresh?cluster_id=c1", &agentquery.AgentError{Code: command.CodeFailed}, http.StatusBadGateway},
	} {
		rec := serve(&fakeCapacity{err: c.err}, c.path)
		if rec.Code != c.code {
			t.Errorf("%s：期望 %d，实际 %d %s", c.name, c.code, rec.Code, rec.Body)
		}
		contract.AssertResponse(t, http.MethodPost, spec, c.code, rec.Body.Bytes())
	}
}

// 容量页「生成方案」记的是谁：没有名字的人交下去的是编号，不是邮箱
func TestCapacity_PlanCreatedByNumber(t *testing.T) {
	who := middleware.Principal{UserID: 7, Name: "lin@example.com", OutsideName: "#7", Level: middleware.RoleAdmin}
	serve := func(h http.HandlerFunc, req *http.Request) {
		h(httptest.NewRecorder(), req.WithContext(middleware.WithPrincipal(req.Context(), who)))
	}
	f := &fakeCapacity{}
	req := httptest.NewRequest(http.MethodPost, "/api/v2/capacity/rightsizing/shop/deployment/catalog/plan?cluster_id=c1", nil)
	for key, value := range map[string]string{"namespace": "shop", "kind": "deployment", "name": "catalog"} {
		req.SetPathValue(key, value)
	}
	if serve(NewCapacityHandler(f).ProposePlan, req); f.actor != "#7" {
		t.Errorf("容量页生成的：%q", f.actor)
	}
}
