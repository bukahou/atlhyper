package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/probes"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

type fakeProbes struct {
	err   error
	host  string
	in    model.ProbeConfigInput
	actor string

	reachable bool
}

func (f *fakeProbes) List(context.Context, string) (*model.ProbeList, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &model.ProbeList{BarSeconds: 1800, CertWarnDays: 7, Items: []model.ProbeItem{
		{Host: "shop.example.com", Path: "/", Expect: probe.Expect2xx, State: model.ProbeStateOK, FailAfter: 3,
			Bars: []model.ProbeBar{{From: "2026-12-01T12:00:00Z", State: model.ProbeBarOK}},
			Last: &model.ProbeLast{Scheme: "https", At: "2026-12-01T12:09:30Z", StatusCode: 200, PhasesMs: probe.Phases{DNS: 12, Connect: 38, TLS: 54, TTFB: 78}, TotalMs: 182},
			Cert: &model.ProbeCert{NotAfter: "2027-01-31T00:00:00Z", DaysLeft: 61, Renewing: true}, Tag: model.ProbeTagReachable},
		{Host: "api.example.com", Path: "/healthz", Expect: probe.Expect2xx3xx, State: model.ProbeStateUnknown, FailAfter: 3,
			Bars: []model.ProbeBar{}, Tag: model.ProbeTagNoData},
	}}, nil
}
func (f *fakeProbes) Series(_ context.Context, _, host, window string) (*model.ProbeSeries, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &model.ProbeSeries{Host: host, Window: "24h", BucketSeconds: 1800, Points: []model.ProbeSeriesPoint{
		{At: "2026-12-01T12:00:00Z", Count: 60, Failed: 1, PhasesMs: probe.Phases{DNS: 10}, TotalMs: 170},
	}, Count: 60, Failed: 1, LastFailure: &model.ProbeFailure{At: "2026-12-01T12:09:00Z", StatusCode: 404, Responder: &model.ProbeResponder{Server: "gw-a",
		ContentType: "text/plain", ContentTypeMatch: model.ProbeContentTypeDifferent, UsualContentType: "application/json"}}}, nil
}
func (f *fakeProbes) Config(context.Context, string) (*model.ProbeConfigList, error) {
	return &model.ProbeConfigList{
		Items:   []model.ProbeTargetView{{Host: "shop.example.com", Path: "/", Expect: probe.Expect2xx, IntervalSeconds: 30, FailAfter: 3, Configured: true, UpdatedBy: "alice", UpdatedAt: "2026-12-01T00:00:00Z"}},
		Options: model.ProbeConfigOptions{Expects: []string{probe.Expect2xx, probe.Expect2xx3xx}, IntervalMin: 30, IntervalMax: 3600, FailAfterMin: 1, FailAfterMax: 10},
	}, nil
}
func (f *fakeProbes) SetConfig(_ context.Context, host string, in model.ProbeConfigInput, actor string) (*model.ProbeTargetView, error) {
	f.host, f.in, f.actor = host, in, actor
	if f.err != nil {
		return nil, f.err
	}
	return &model.ProbeTargetView{Host: host, Path: *in.Path, Expect: *in.Expect, IntervalSeconds: *in.IntervalSeconds, FailAfter: *in.FailAfter, Configured: true, UpdatedBy: actor, UpdatedAt: "2026-12-01T00:00:00Z"}, nil
}

func (f *fakeProbes) ConfirmOutside(_ context.Context, clusterID, host string, reachable bool, actor string) error {
	f.host, f.actor, f.in.ClusterID, f.reachable = host, actor, clusterID, reachable
	return f.err
}

// 从外面打得开的确认：谁确认的取自登录主体；缺一项不当成撤回
func TestProbes_ConfirmOutside(t *testing.T) {
	const spec = "/api/v2/probes/outside/{host}"
	for name, c := range map[string]struct {
		body string
		err  error
		want int
	}{
		"确认":      {`{"clusterId":"c1","reachable":true}`, nil, http.StatusNoContent},
		"撤回":      {`{"clusterId":"c1","reachable":false}`, nil, http.StatusNoContent},
		"没说打不打得开": {`{"clusterId":"c1"}`, nil, http.StatusBadRequest},
		"没说哪个集群":  {`{"reachable":true}`, nil, http.StatusBadRequest},
		"路由里没有":   {`{"clusterId":"c1","reachable":true}`, model.ErrProbeHostUnknown, http.StatusNotFound},
	} {
		f := &fakeProbes{err: c.err}
		mux := http.NewServeMux()
		mux.HandleFunc("PUT "+spec, NewProbesHandler(f).ConfirmOutside)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/v2/probes/outside/shop.example.com", strings.NewReader(c.body)))
		if rec.Code != c.want {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
		if c.want != http.StatusNoContent {
			contract.AssertResponse(t, http.MethodPut, spec, c.want, rec.Body.Bytes())
		}
		if c.want == http.StatusNoContent && (f.host != "shop.example.com" || f.actor != "unknown" || f.in.ClusterID != "c1" || f.reachable != (name == "确认")) {
			t.Errorf("%s：%+v", name, f)
		}
	}
}

func TestProbes_Responses(t *testing.T) {
	serve := func(svc probes.Probes, method, path, body string) *httptest.ResponseRecorder {
		h := NewProbesHandler(svc)
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v2/probes", h.List)
		mux.HandleFunc("GET /api/v2/probes/config", h.Config)
		mux.HandleFunc("GET /api/v2/probes/{host}/series", h.Series)
		mux.HandleFunc("PUT /api/v2/probes/config/{host}", h.SetConfig)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	ok := &fakeProbes{}
	for _, c := range []struct{ method, path, spec string }{
		{http.MethodGet, "/api/v2/probes?cluster_id=c1", "/api/v2/probes"},
		{http.MethodGet, "/api/v2/probes/config?cluster_id=c1", "/api/v2/probes/config"},
		{http.MethodGet, "/api/v2/probes/shop.example.com/series?cluster_id=c1&window=24h", "/api/v2/probes/{host}/series"},
	} {
		rec := serve(ok, c.method, c.path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s：%d %s", c.path, rec.Code, rec.Body)
		}
		contract.AssertResponse(t, c.method, c.spec, http.StatusOK, rec.Body.Bytes())
	}

	body := `{"clusterId":"c1","path":"/healthz","expect":"2xx_3xx","intervalSeconds":60,"failAfter":5}`
	rec := serve(ok, http.MethodPut, "/api/v2/probes/config/shop.example.com", body)
	if rec.Code != http.StatusOK || ok.host != "shop.example.com" || ok.actor != "unknown" || *ok.in.FailAfter != 5 {
		t.Fatalf("改配置：%d %s %+v", rec.Code, rec.Body, ok)
	}
	contract.AssertResponse(t, http.MethodPut, "/api/v2/probes/config/{host}", http.StatusOK, rec.Body.Bytes())

	for name, c := range map[string]struct {
		svc    *fakeProbes
		method string
		path   string
		body   string
		want   int
		spec   string
	}{
		"缺 cluster_id": {&fakeProbes{}, http.MethodGet, "/api/v2/probes", "", 400, "/api/v2/probes"},
		"多了字段":         {&fakeProbes{}, http.MethodPut, "/api/v2/probes/config/a.example.com", `{"clusterId":"c1","x":1}`, 400, "/api/v2/probes/config/{host}"},
		"服务说不合格":       {&fakeProbes{err: probes.ErrInvalidParams}, http.MethodPut, "/api/v2/probes/config/a.example.com", body, 400, "/api/v2/probes/config/{host}"},
		"某一项不合格":       {&fakeProbes{err: fmt.Errorf("%w：%w", probes.ErrInvalidParams, &probe.TargetProblem{Field: "intervalSeconds", Problem: probe.ProblemOutOfRange, Params: map[string]any{"min": 30, "max": 3600}})}, http.MethodPut, "/api/v2/probes/config/a.example.com", body, 400, "/api/v2/probes/config/{host}"},
		"路由里没有":        {&fakeProbes{err: model.ErrProbeHostUnknown}, http.MethodPut, "/api/v2/probes/config/a.example.com", body, 404, "/api/v2/probes/config/{host}"},
		"Agent 查不到":    {&fakeProbes{err: &probes.AgentQueryError{Code: command.CodeNotConfigured}}, http.MethodGet, "/api/v2/probes?cluster_id=c1", "", 502, "/api/v2/probes"},
		"窗口不合格":        {&fakeProbes{err: probes.ErrInvalidParams}, http.MethodGet, "/api/v2/probes/a.example.com/series?cluster_id=c1&window=24h", "", 400, "/api/v2/probes/{host}/series"},
	} {
		rec := serve(c.svc, c.method, c.path, c.body)
		if rec.Code != c.want {
			t.Errorf("%s：期望 %d，实际 %d %s", name, c.want, rec.Code, rec.Body)
			continue
		}
		contract.AssertResponse(t, c.method, c.spec, c.want, rec.Body.Bytes())
	}
	if rec := serve(nil, http.MethodGet, "/api/v2/probes?cluster_id=c1", ""); rec.Code != http.StatusNotFound {
		t.Errorf("没接上：%d", rec.Code)
	}
}
