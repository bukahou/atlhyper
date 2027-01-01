package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/onboard/conformance"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	"AtlHyper/model/metrics"
)

// fakeConformance 按给定的 OTel 走真的判定与裁剪
type fakeConformance struct{ otel *cluster.OTelSnapshot }

func (f fakeConformance) GetServiceConformance(_ context.Context, _, ns, name string, env *string, canSeeNames bool) (*model.ConformanceView, error) {
	return conformance.ServiceView(f.otel, ns, name, env, canSeeNames, nil), nil
}

func (f fakeConformance) GetOTelSnapshot(context.Context, string) (*cluster.OTelSnapshot, error) {
	return f.otel, nil
}

func (f fakeConformance) ListConformance(_ context.Context, _ string, env *string) (*model.ConformanceListView, error) {
	return conformance.ListView(f.otel, env, nil), nil
}

func serveConformance(t *testing.T, otel *cluster.OTelSnapshot, level int, path string) *httptest.ResponseRecorder {
	t.Helper()
	h := NewConformanceHandler(fakeConformance{otel: otel}, nil)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/observe/services/{namespace}/{name}/conformance", h.Service)
	mux.HandleFunc("GET /api/v2/observe/conformance", h.List)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	mux.ServeHTTP(rec, req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: level})))
	return rec
}

func conformanceOTel() *cluster.OTelSnapshot {
	s := apm.ServiceConformance{Namespace: "shop", Name: "checkout", Environment: "prod",
		ResourceKeys: []string{"service.name", "deployment.environment", "cluster.name", "service.version"},
		SpanKinds:    []apm.ConformanceSpanKind{{Kind: apm.SpanKindServer, Spans: 3, Keys: []string{"http.method", "http.host"}}},
		VersionSpans: 3, VersionFromImage: 3,
		Metrics: []apm.ConformanceMetric{{Name: "go.goroutine.count", Type: apm.MetricTypeGauge}}}
	services := []apm.ServiceConformance{s}
	return &cluster.OTelSnapshot{Conformance: &apm.ConformanceReport{CheckedAt: time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC), WindowMinutes: 15,
		Digest: apm.ConformanceDigest(services), Full: true, Services: services}}
}

// 访客（0 级）拿不到「收到了但不认识的名字」，能看链路属性的人（1 级）拿得到；响应符合规格
func TestConformance_UnrecognizedByPermission(t *testing.T) {
	const path = "/api/v2/observe/services/shop/checkout/conformance?cluster_id=c1&env=prod"
	var guest, viewer model.ConformanceView
	rec := serveConformance(t, conformanceOTel(), middleware.RoleMember, path)
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &guest) != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/services/{namespace}/{name}/conformance", http.StatusOK, rec.Body.Bytes(),
		"unrecognized.names[].name", "unrecognized.names[].reason")
	if !guest.Unrecognized.Hidden || len(guest.Unrecognized.Names) != 0 || guest.Unrecognized.Count != 3 {
		t.Errorf("访客：%+v", guest.Unrecognized)
	}
	rec = serveConformance(t, conformanceOTel(), middleware.RoleViewer, path)
	if json.Unmarshal(rec.Body.Bytes(), &viewer) != nil || viewer.Unrecognized.Hidden || len(viewer.Unrecognized.Names) != 3 {
		t.Errorf("1 级：%s", rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/services/{namespace}/{name}/conformance", http.StatusOK, rec.Body.Bytes())
}

// 旧版 Agent：不显示成全部缺（状态 unsupported、没有检查项）；一览同样
func TestConformance_OldAgentNotAllMissing(t *testing.T) {
	old := &cluster.OTelSnapshot{MetricsNodes: make([]metrics.NodeMetrics, 2)}
	var v model.ConformanceView
	rec := serveConformance(t, old, middleware.RoleViewer, "/api/v2/observe/services/shop/checkout/conformance?cluster_id=c1")
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if v.Status != model.ConformanceStatusUnsupported || len(v.Items) != 0 || v.Summary.Missing != 0 {
		t.Errorf("%+v", v)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/services/{namespace}/{name}/conformance", http.StatusOK, rec.Body.Bytes(), conformanceItemPaths...)
	var list model.ConformanceListView
	rec = serveConformance(t, old, middleware.RoleMember, "/api/v2/observe/conformance?cluster_id=c1")
	if json.Unmarshal(rec.Body.Bytes(), &list) != nil || list.Status != model.ConformanceStatusUnsupported || len(list.Rows) != 0 {
		t.Errorf("一览：%s", rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/conformance", http.StatusOK, rec.Body.Bytes(), append(completeRowPaths,
		"rows[].namespace", "rows[].name", "rows[].environment", "rows[].summary", "rows[].summary.present", "rows[].summary.legacy",
		"rows[].summary.missing", "rows[].summary.notApplicable", "rows[].missing", "rows[].legacy", "rows[].unrecognized",
		"keys[].key", "keys[].missing", "keys[].legacy")...)
	rec = serveConformance(t, conformanceOTel(), middleware.RoleMember, "/api/v2/observe/conformance?cluster_id=c1")
	contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/conformance", http.StatusOK, rec.Body.Bytes(), completeRowPaths...)
	if rec := serveConformance(t, old, middleware.RoleMember, "/api/v2/observe/conformance"); rec.Code != http.StatusBadRequest {
		t.Errorf("缺 cluster_id：%d", rec.Code)
	}
}

// 测试里的服务没有都报齐的（与 rows 同一个形状，切开的规则在 conformance 包里测）
var completeRowPaths = []string{"complete[].namespace", "complete[].name", "complete[].environment", "complete[].summary", "complete[].summary.present", "complete[].summary.legacy",
	"complete[].summary.missing", "complete[].summary.notApplicable", "complete[].missing", "complete[].legacy", "complete[].unrecognized"}

// 没有结果时（旧版 Agent 等）响应里不会出现的检查项字段
var conformanceItemPaths = []string{"items[].affects", "items[].grade", "items[].group", "items[].key", "items[].notes", "items[].notes[].basis",
	"items[].notes[].code", "items[].notes[].params", "items[].seen", "items[].source", "items[].state", "items[].wanted",
	"service", "service.environment", "service.name", "service.namespace", "unrecognized.names[].name", "unrecognized.names[].reason"}

type fakeRecheck struct {
	view        *model.ConformanceView
	err         error
	canSeeNames bool
}

func (f *fakeRecheck) Recheck(_ context.Context, _, _, _ string, _ *string, canSeeNames bool) (*model.ConformanceView, error) {
	f.canSeeNames = canSeeNames
	return f.view, f.err
}

func serveRecheck(t *testing.T, rc ConformanceRechecker, level int) *httptest.ResponseRecorder {
	t.Helper()
	h := NewConformanceHandler(fakeConformance{otel: conformanceOTel()}, rc)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v2/observe/services/{namespace}/{name}/conformance/recheck", h.Recheck)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v2/observe/services/shop/checkout/conformance/recheck?cluster_id=c1", nil)
	mux.ServeHTTP(rec, req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: level})))
	return rec
}

// 立刻重查：成功时与体检卡同形；刚查过 429 rate_limited 带 Retry-After；集群不在线 503；没接上 404
func TestConformanceRecheck_Responses(t *testing.T) {
	view := conformance.ServiceView(conformanceOTel(), "shop", "checkout", nil, true, nil)
	rc := &fakeRecheck{view: view}
	rec := serveRecheck(t, rc, middleware.RoleViewer)
	if rec.Code != http.StatusOK || !rc.canSeeNames {
		t.Fatalf("%d %s（能看链路属性 = %v）", rec.Code, rec.Body, rc.canSeeNames)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/observe/services/{namespace}/{name}/conformance/recheck", http.StatusOK, rec.Body.Bytes())

	rec = serveRecheck(t, &fakeRecheck{err: &conformance.RecheckTooSoonError{RetryAfter: 41500 * time.Millisecond}}, middleware.RoleViewer)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "42" || !json.Valid(rec.Body.Bytes()) {
		t.Fatalf("刚查过：%d %q %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body)
	}
	var ve handler.ViewError
	if json.Unmarshal(rec.Body.Bytes(), &ve) != nil || ve.Code != handler.CodeRateLimited {
		t.Errorf("错误码 = %q", ve.Code)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/observe/services/{namespace}/{name}/conformance/recheck", http.StatusTooManyRequests, rec.Body.Bytes())

	if rec = serveRecheck(t, &fakeRecheck{err: model.ErrClusterOffline}, middleware.RoleViewer); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("集群不在线：%d", rec.Code)
	}
	if rec = serveRecheck(t, &fakeRecheck{err: &conformance.RecheckAgentError{Code: "unavailable"}}, middleware.RoleViewer); rec.Code != http.StatusBadGateway {
		t.Errorf("Agent 现查失败：%d", rec.Code)
	}
	if rec = serveRecheck(t, nil, middleware.RoleViewer); rec.Code != http.StatusNotFound {
		t.Errorf("没接上：%d", rec.Code)
	}
}

type countingRecheck struct{ calls int }

func (c *countingRecheck) Recheck(context.Context, string, string, string, *string, bool) (*model.ConformanceView, error) {
	c.calls++
	return &model.ConformanceView{}, nil
}

// 快照里没见过的服务名不下发现查：404 not_found；阳性对照：见过的照常下发
func TestConformanceRecheck_UnknownServiceNotDispatched(t *testing.T) {
	serve := func(name string, rc ConformanceRechecker) *httptest.ResponseRecorder {
		h := NewConformanceHandler(fakeConformance{otel: conformanceOTel()}, rc)
		mux := http.NewServeMux()
		mux.HandleFunc("POST /api/v2/observe/services/{namespace}/{name}/conformance/recheck", h.Recheck)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v2/observe/services/shop/"+name+"/conformance/recheck?cluster_id=c1", nil)
		mux.ServeHTTP(rec, req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: middleware.RoleViewer})))
		return rec
	}
	rc := &countingRecheck{}
	rec := serve("no-such-service", rc)
	var ve handler.ViewError
	if rec.Code != http.StatusNotFound || json.Unmarshal(rec.Body.Bytes(), &ve) != nil || ve.Code != handler.CodeNotFound || rc.calls != 0 {
		t.Fatalf("没见过的服务名：%d %s，下发 %d 次", rec.Code, rec.Body, rc.calls)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/observe/services/{namespace}/{name}/conformance/recheck", http.StatusNotFound, rec.Body.Bytes())
	if rec = serve("checkout", rc); rec.Code != http.StatusOK || rc.calls != 1 {
		t.Fatalf("见过的服务名照常下发：%d %s，下发 %d 次", rec.Code, rec.Body, rc.calls)
	}
}

// 这个集群排着的查询满了：429 rate_limited，带 Retry-After
func TestConformanceRecheck_QueryBacklogFull(t *testing.T) {
	rec := serveRecheck(t, &fakeRecheck{err: fmt.Errorf("%w: %w", model.ErrEnqueueFailed, mq.ErrQueryBacklogFull)}, middleware.RoleViewer)
	var ve handler.ViewError
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || json.Unmarshal(rec.Body.Bytes(), &ve) != nil || ve.Code != handler.CodeRateLimited {
		t.Fatalf("%d %q %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/observe/services/{namespace}/{name}/conformance/recheck", http.StatusTooManyRequests, rec.Body.Bytes())
}
