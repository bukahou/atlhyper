package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/handler/handlertest"
	"AtlHyper/atlhyper_master/intake/agentquery"
	"AtlHyper/atlhyper_master/intake/podmetrics"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/command"
)

type fakePodMetrics struct {
	ns, name, kind, metric string
	w                      podmetrics.Window
	err                    error
}

func podSeriesView() *model.PodSeriesView {
	at, high, worst := "2026-12-01T03:01:50Z", model.ThrottlingLevelHigh, "checkout-2"
	return &model.PodSeriesView{Metric: "memory", Unit: model.PodUnitBytes, Limit: handlertest.Fptr(512 << 20), Request: handlertest.Fptr(256 << 20), StepSeconds: 30,
		Points:    []model.PodSeriesPoint{{At: "2026-12-01T03:00:00Z", Value: 300 << 20, Max: 320 << 20, LimitRatio: handlertest.Fptr(58.6), MaxLimitRatio: handlertest.Fptr(62.5), Pods: 2}},
		Freshness: model.PodSeriesFreshness{LastAt: &at},
		Throttling: &model.PodThrottling{Status: model.ThrottlingMeasured, Level: &high, Containers: []model.ContainerThrottling{{Name: "app", Status: model.ThrottlingMeasured,
			Level: &high, Pct: handlertest.Fptr(20), WorstPod: &worst, WorstPct: handlertest.Fptr(35), StoppedSeconds: handlertest.Fptr(34)}}}}
}

func (f *fakePodMetrics) PodSeries(_ context.Context, _, ns, pod, metric string, w podmetrics.Window) (*model.PodSeriesView, error) {
	f.ns, f.name, f.metric, f.w = ns, pod, metric, w
	if f.err != nil {
		return nil, f.err
	}
	return podSeriesView(), nil
}

func (f *fakePodMetrics) WorkloadSeries(_ context.Context, _, ns, kind, name, metric string, w podmetrics.Window) (*model.PodSeriesView, error) {
	f.ns, f.kind, f.name, f.metric, f.w = ns, kind, name, metric, w
	if f.err != nil {
		return nil, f.err
	}
	return podSeriesView(), nil
}

const (
	podSeriesSpec      = "/api/v2/observe/metrics/pods/{namespace}/{name}/series"
	workloadSeriesSpec = "/api/v2/observe/metrics/workloads/{namespace}/{kind}/{name}/series"
)

func servePodSeries(svc podmetrics.PodMetrics, path string) *httptest.ResponseRecorder {
	h := NewPodSeriesHandler(svc)
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+podSeriesSpec, h.Pod)
	mux.HandleFunc("GET "+workloadSeriesSpec, h.Workload)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestPodSeries_Responses(t *testing.T) {
	f := &fakePodMetrics{}
	rec := servePodSeries(f, "/api/v2/observe/metrics/pods/shop/checkout-1/series?cluster_id=c1&metric=memory&from=2026-12-01T03:00:00Z&to=2026-12-01T04:00:00Z")
	if rec.Code != http.StatusOK || f.ns != "shop" || f.name != "checkout-1" || f.metric != "memory" || !f.w.From.Equal(time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)) {
		t.Fatalf("一个 Pod：%d %s %+v", rec.Code, rec.Body, f)
	}
	contract.AssertResponse(t, http.MethodGet, podSeriesSpec, http.StatusOK, rec.Body.Bytes())

	rec = servePodSeries(f, "/api/v2/observe/metrics/workloads/shop/deployment/checkout/series?cluster_id=c1&metric=cpu")
	if rec.Code != http.StatusOK || f.kind != "deployment" || f.metric != "cpu" || f.w.To.Sub(f.w.From) != time.Hour {
		t.Fatalf("工作负载，默认最近 1 小时：%d %s %+v", rec.Code, rec.Body, f)
	}
	contract.AssertResponse(t, http.MethodGet, workloadSeriesSpec, http.StatusOK, rec.Body.Bytes())
}

func TestPodSeries_Errors(t *testing.T) {
	path := "/api/v2/observe/metrics/workloads/shop/deployment/checkout/series?cluster_id=c1&metric=memory"
	for _, c := range []struct {
		name string
		path string
		err  error
		code int
	}{
		{"缺 cluster_id", "/api/v2/observe/metrics/workloads/shop/deployment/checkout/series?metric=memory", nil, http.StatusBadRequest},
		{"时间不对", path + "&from=yesterday", nil, http.StatusBadRequest},
		{"参数不合格", path, podmetrics.ErrInvalidParams, http.StatusBadRequest},
		{"指令参数不合格", path, agentquery.ErrInvalidQuery, http.StatusBadRequest},
		{"没有这个工作负载", path, podmetrics.ErrWorkloadNotFound, http.StatusNotFound},
		{"集群不在线", path, model.ErrClusterOffline, http.StatusServiceUnavailable},
		{"等太久", path, context.DeadlineExceeded, http.StatusGatewayTimeout},
		{"Agent 查询超时", path, &agentquery.AgentError{Code: command.CodeTimeout}, http.StatusGatewayTimeout},
		{"Agent 查询失败", path, &agentquery.AgentError{Code: command.CodeFailed}, http.StatusBadGateway},
	} {
		rec := servePodSeries(&fakePodMetrics{err: c.err}, c.path)
		if rec.Code != c.code {
			t.Errorf("%s：期望 %d，实际 %d %s", c.name, c.code, rec.Code, rec.Body)
			continue
		}
		contract.AssertResponse(t, http.MethodGet, workloadSeriesSpec, c.code, rec.Body.Bytes())
	}
	if rec := servePodSeries(nil, path); rec.Code != http.StatusNotFound {
		t.Errorf("没接上：%d", rec.Code)
	}
}
