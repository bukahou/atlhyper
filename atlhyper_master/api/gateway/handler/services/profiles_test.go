package services

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/handler/handlertest"
	"AtlHyper/atlhyper_master/services/profiles"
	"AtlHyper/atlhyper_master/shared/model"
)

type fakeProfiles struct {
	req   model.ProfileCaptureRequest
	actor string
	err   error
}

var sampleEnv = "dev"

func sampleProfile() *model.Profile {
	return &model.Profile{
		ProfileSummary: model.ProfileSummary{
			ID: "prof-1", Kind: "goroutine", Environment: &sampleEnv, Pod: "checkout-1", Seconds: 0, CapturedAt: "2026-12-01T03:00:00Z",
			RequestedBy: model.ProfileRequester{Kind: "plan", Name: "", PlanID: "plan-1"},
			Total:       model.ProfileTotal{Value: 104, Unit: "goroutines"},
			Note:        &model.ProfileNote{Code: "profile.blocked_on_db", Params: map[string]any{"count": 40, "pct": 38.4}},
			SizeBytes:   1200,
		},
		Namespace: "shop", Service: "checkout",
		Tree: model.ProfileNode{Name: "all", Value: 104, Class: "lib", Children: []model.ProfileNode{
			{Name: "shop/httpapi.(*Handler).PostCheckout", Value: 16, Class: "blocked", Children: []model.ProfileNode{}},
		}},
		Top: []model.ProfileTopItem{{Label: model.ProfileLabel{Code: "profile.idle_conns", Raw: "net/http.(*persistConn).readLoop"}, Value: 38, Class: "lib"}},
	}
}

func (f *fakeProfiles) Targets(context.Context, string, string, string, *string) (*model.ProfileTargets, error) {
	return &model.ProfileTargets{Instrumented: true, Reason: "", Pods: []model.ProfileTargetPod{{Name: "checkout-1", Ready: true}},
		Kinds: []string{"cpu", "heap", "goroutine"}, CPUSeconds: []int{10, 30}, PortName: "pprof"}, nil
}
func (f *fakeProfiles) Capture(_ context.Context, req model.ProfileCaptureRequest, actor string, _ int64) (*model.Profile, error) {
	f.req, f.actor = req, actor
	if f.err != nil {
		return nil, f.err
	}
	return sampleProfile(), nil
}
func (f *fakeProfiles) List(context.Context, string, string, string, *string) (*model.ProfileList, error) {
	return &model.ProfileList{Items: []model.ProfileSummary{sampleProfile().ProfileSummary}}, nil
}
func (f *fakeProfiles) Get(_ context.Context, id string) (*model.Profile, error) {
	if id != "prof-1" {
		return nil, model.ErrProfileNotFound
	}
	return sampleProfile(), nil
}

var _ profiles.Profiles = (*fakeProfiles)(nil)

func TestProfiles_Responses(t *testing.T) {
	serve := func(svc profiles.Profiles, method, path, body string) *httptest.ResponseRecorder {
		h := NewProfilesHandler(svc)
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v2/profiles/targets", h.Targets)
		mux.HandleFunc("GET /api/v2/profiles", h.List)
		mux.HandleFunc("GET /api/v2/profiles/{id}", h.Get)
		mux.HandleFunc("POST /api/v2/profiles", h.Capture)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	f := &fakeProfiles{}
	q := "?cluster_id=c1&namespace=shop&service=checkout&env=dev"
	for _, c := range []struct{ path, spec string }{
		{"/api/v2/profiles/targets" + q, "/api/v2/profiles/targets"},
		{"/api/v2/profiles" + q, "/api/v2/profiles"},
		{"/api/v2/profiles/prof-1", "/api/v2/profiles/{id}"},
	} {
		rec := serve(f, http.MethodGet, c.path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s：%d %s", c.path, rec.Code, rec.Body)
		}
		contract.AssertResponse(t, http.MethodGet, c.spec, http.StatusOK, rec.Body.Bytes())
	}
	if rec := serve(f, http.MethodGet, "/api/v2/profiles?cluster_id=c1", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("缺参数：%d", rec.Code)
	}
	rec := serve(f, http.MethodGet, "/api/v2/profiles/prof-x", "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("没有：%d", rec.Code)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/profiles/{id}", http.StatusNotFound, rec.Body.Bytes())

	body := `{"clusterId":"c1","namespace":"shop","service":"checkout","pod":"checkout-1","kind":"cpu","seconds":10}`
	rec = serve(f, http.MethodPost, "/api/v2/profiles", body)
	if rec.Code != http.StatusCreated || f.req.Pod != "checkout-1" || f.actor != "unknown" {
		t.Fatalf("抓：%d %s %+v", rec.Code, rec.Body, f.req)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/profiles", http.StatusCreated, rec.Body.Bytes())
	for name, c := range map[string]struct {
		body   string
		err    error
		status int
	}{
		"多了字段":      {`{"pod":"x","url":"http://x"}`, nil, http.StatusBadRequest},
		"不能抓的 Pod":  {body, model.ErrProfileTarget, http.StatusBadRequest},
		"参数不合格":     {body, fmt.Errorf("%w：秒数", model.ErrProfileInvalid), http.StatusBadRequest},
		"Agent 没抓到": {body, fmt.Errorf("%w：timeout", model.ErrProfileUnreached), http.StatusBadGateway},
	} {
		rec := serve(&fakeProfiles{err: c.err}, http.MethodPost, "/api/v2/profiles", c.body)
		if rec.Code != c.status {
			t.Errorf("%s：期望 %d，实际 %d", name, c.status, rec.Code)
		}
		contract.AssertResponse(t, http.MethodPost, "/api/v2/profiles", c.status, rec.Body.Bytes())
	}
	if rec := serve(nil, http.MethodGet, "/api/v2/profiles/targets"+q, ""); rec.Code != http.StatusNotFound {
		t.Errorf("没接上：%d", rec.Code)
	}
}

// 抓一次剖析：对象是抓的那个 Pod
func TestProfiles_CaptureRecordsAuditTarget(t *testing.T) {
	h := NewProfilesHandler(&fakeProfiles{})
	body := `{"clusterId":"c1","namespace":"shop","service":"checkout","pod":"checkout-1","kind":"cpu","seconds":10}`
	got := handlertest.AuditedTarget(t, "profile", "POST /api/v2/profiles", http.MethodPost, "/api/v2/profiles", body, h.Capture)
	if got == nil || got.Namespace != "shop" || got.Name != "checkout-1" {
		t.Errorf("对象：%+v", got)
	}
}
