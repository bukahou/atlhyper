package settings

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/handler/handlertest"
	"AtlHyper/atlhyper_master/shared/model"
)

type fakeConditions struct {
	err   error
	actor string
	id    string
}

func fullCondition(current bool) *model.AlertCondition {
	env := "prod"
	c := &model.AlertCondition{ID: "cond-1", ClusterID: "c1", Name: "下单错误率", Source: "metric",
		Target: model.ConditionTarget{Kind: "service", Namespace: "shop", Name: "checkout", Env: &env}, Metric: "service.error_rate", Op: "gt",
		Threshold: model.ConditionThreshold{Value: 5, Unit: "percent"}, ForSeconds: 300, Severity: "critical", Enabled: true,
		IncidentID: "inc-1", CreatedBy: "alice", CreatedAt: "2026-12-01T05:00:00Z", UpdatedAt: "2026-12-01T05:00:00Z"}
	if current {
		c.Current = &model.ConditionCurrent{Value: 3.4, Unit: "percent", Ratio: 0.68, Breached: false, Entity: "shop/service/checkout", Matched: 1}
		c.Overlap = &model.ConditionOverlap{Detector: model.DetectorProbeUnreachable, Enabled: true}
		c.TargetError = &model.ConditionTargetError{Fingerprint: "0123456789abcdef", Service: "checkout", Namespace: "shop", Operation: "GET /v1/items/{id}", Call: true, Peer: "inventory.example.com", Method: "GET", StatusCode: 503}
	}
	return c
}

func (f *fakeConditions) List(context.Context, string) (*model.ConditionList, error) {
	return &model.ConditionList{Conditions: []*model.AlertCondition{fullCondition(true), fullCondition(false)}, Options: model.ConditionOptionsNow(),
		Services: []model.ConditionServiceOption{{Namespace: "shop", Name: "checkout-dev", Workload: "Deployment/checkout", Environments: []string{"dev", "prod"}}}}, f.err
}
func (f *fakeConditions) Create(_ context.Context, _ model.ConditionInput, actor string) (*model.AlertCondition, error) {
	f.actor = actor
	return fullCondition(true), f.err
}
func (f *fakeConditions) Update(_ context.Context, id string, _ model.ConditionInput) (*model.AlertCondition, error) {
	f.id = id
	return fullCondition(true), f.err
}
func (f *fakeConditions) Delete(_ context.Context, id string) error   { f.id = id; return f.err }
func (f *fakeConditions) Name(context.Context, string) (string, bool) { return "", false }
func (f *fakeConditions) ClusterOf(context.Context, string) (string, bool) {
	return "", false
}
func (f *fakeConditions) Preview(_ context.Context, in model.ConditionInput) (*model.ConditionPreview, error) {
	if in.Metric == "probe.cert_days_left" { // 回放不了的一种
		return &model.ConditionPreview{Fires: []model.ConditionFire{}, UnsupportedReason: model.PreviewNoCertHistory, DaysBack: 7}, f.err
	}
	return &model.ConditionPreview{Supported: true, Fires: []model.ConditionFire{{At: "2026-11-26T10:00:00Z", DurationSeconds: 3600}}, FireCount: 1,
		EvaluatedPoints: 168, StepSeconds: 3600, DaysBack: 7, DataFrom: model.WatchedWithin(time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC), time.Time{})}, f.err
}

const conditionBody = `{"clusterId":"c1","name":"下单错误率","source":"metric","target":{"kind":"service","namespace":"shop","name":"checkout"},` +
	`"metric":"service.error_rate","op":"gt","threshold":5,"forSeconds":300,"severity":"critical","enabled":true}`

func TestConditions_Responses(t *testing.T) {
	serve := func(f *fakeConditions, method, path, body string) *httptest.ResponseRecorder {
		h := NewConditionsHandler(f)
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v2/notify/conditions", h.List)
		mux.HandleFunc("POST /api/v2/notify/conditions", h.Create)
		mux.HandleFunc("PUT /api/v2/notify/conditions/{id}", h.Update)
		mux.HandleFunc("DELETE /api/v2/notify/conditions/{id}", h.Delete)
		mux.HandleFunc("POST /api/v2/notify/conditions/preview", h.Preview)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	ok := &fakeConditions{}
	rec := serve(ok, http.MethodGet, "/api/v2/notify/conditions?cluster_id=c1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("列表：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/notify/conditions", http.StatusOK, rec.Body.Bytes())
	if strings.Contains(rec.Body.String(), "inventory.example.com") || strings.Contains(rec.Body.String(), "/v1/items/") || !strings.Contains(rec.Body.String(), `"statusCode":503`) {
		t.Errorf("没有 traces.read 的请求：被调的路径与对端隐去，状态码留下：%s", rec.Body)
	}
	rec = serve(ok, http.MethodPost, "/api/v2/notify/conditions", conditionBody)
	if rec.Code != http.StatusCreated || ok.actor != "unknown" {
		t.Fatalf("新建：%d %s %q", rec.Code, rec.Body, ok.actor)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/notify/conditions", http.StatusCreated, rec.Body.Bytes())
	rec = serve(ok, http.MethodPut, "/api/v2/notify/conditions/cond-1", conditionBody)
	if rec.Code != http.StatusOK || ok.id != "cond-1" {
		t.Fatalf("修改：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodPut, "/api/v2/notify/conditions/{id}", http.StatusOK, rec.Body.Bytes())
	rec = serve(ok, http.MethodPost, "/api/v2/notify/conditions/preview", conditionBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("回放：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/notify/conditions/preview", http.StatusOK, rec.Body.Bytes(), "unsupportedReason") // 回放得了时没有原因
	rec = serve(ok, http.MethodPost, "/api/v2/notify/conditions/preview", `{"clusterId":"c1","name":"证书","source":"probe","target":{"kind":"host","namespace":"","name":"shop.example.com"},`+
		`"metric":"probe.cert_days_left","op":"lt","threshold":14,"forSeconds":0,"severity":"high","enabled":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("回放不了：%d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodPost, "/api/v2/notify/conditions/preview", http.StatusOK, rec.Body.Bytes())
	if !strings.Contains(rec.Body.String(), `"unsupportedReason":"cert_history"`) {
		t.Errorf("回放不了时带原因：%s", rec.Body)
	}
	if rec := serve(ok, http.MethodDelete, "/api/v2/notify/conditions/cond-1", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("删除：%d", rec.Code)
	}

	for name, c := range map[string]struct {
		f      *fakeConditions
		method string
		path   string
		body   string
		code   int
		spec   string
	}{
		"缺 cluster_id": {ok, http.MethodGet, "/api/v2/notify/conditions", "", 400, "/api/v2/notify/conditions"},
		"多了字段":         {ok, http.MethodPost, "/api/v2/notify/conditions", `{"x":1}`, 400, "/api/v2/notify/conditions"},
		"不合格":          {&fakeConditions{err: fmt.Errorf("%w：x", model.ErrConditionInvalid)}, http.MethodPost, "/api/v2/notify/conditions", conditionBody, 400, "/api/v2/notify/conditions"},
		"太多":           {&fakeConditions{err: fmt.Errorf("%w：x", model.ErrConditionTooMany)}, http.MethodPost, "/api/v2/notify/conditions", conditionBody, 400, "/api/v2/notify/conditions"},
		"改的没有":         {&fakeConditions{err: model.ErrConditionNotFound}, http.MethodPut, "/api/v2/notify/conditions/cond-x", conditionBody, 404, "/api/v2/notify/conditions/{id}"},
		"删的没有":         {&fakeConditions{err: model.ErrConditionNotFound}, http.MethodDelete, "/api/v2/notify/conditions/cond-x", "", 404, "/api/v2/notify/conditions/{id}"},
	} {
		rec := serve(c.f, c.method, c.path, c.body)
		if rec.Code != c.code {
			t.Errorf("%s：期望 %d，实际 %d %s", name, c.code, rec.Code, rec.Body)
			continue
		}
		contract.AssertResponse(t, c.method, c.spec, c.code, rec.Body.Bytes())
	}
}

// 新建告警条件：对象是新条件的编号（与修改、删除的对象一栏同一种写法）
func TestConditions_CreateRecordsAuditTarget(t *testing.T) {
	h := NewConditionsHandler(&fakeConditions{})
	got := handlertest.AuditedTarget(t, "alert_condition", "POST /api/v2/notify/conditions", http.MethodPost, "/api/v2/notify/conditions", conditionBody, h.Create)
	if got == nil || got.Kind != "alert_condition" || got.Name != "cond-1" {
		t.Errorf("对象：%+v", got)
	}
}
