package observe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/metrics"
)

// 只实现契约测试用到的两个查询，其余方法不会被调用
type metricsQueryStub struct {
	ObserveQuery
	views     []model.NodeMetricsView
	health    *model.HardwareHealthResponse
	summary   *model.InfraSummary
	detail    *model.NodeDetailView
	freshness *model.FreshnessResponse
}

func (s metricsQueryStub) ListNodeMetricsViews(context.Context, string) ([]model.NodeMetricsView, error) {
	return s.views, nil
}

func (s metricsQueryStub) GetHardwareHealth(context.Context, string) (*model.HardwareHealthResponse, error) {
	return s.health, nil
}

var metricsEnumSamples = []any{model.HardwareGood, metrics.ProfileRaspi5, model.ToneWarn, model.NodeChartMemPressure, model.NICDropped}

func serveMetrics(t *testing.T, h http.HandlerFunc, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, path+"?cluster_id=c1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	return rec
}

// 节点指标列表：每个字段都填上值，响应须与规格逐项一致
func TestMetricsNodes_MatchesSpec(t *testing.T) {
	var view model.NodeMetricsView
	contract.Fill(&view, metricsEnumSamples...)
	h := NewObserveHandler(nil, metricsQueryStub{views: []model.NodeMetricsView{view}})

	rec := serveMetrics(t, h.MetricsNodes, "/api/v2/observe/metrics/nodes")
	contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/metrics/nodes", http.StatusOK, rec.Body.Bytes())
}

// 硬件健康矩阵：同上
func TestMetricsHardware_MatchesSpec(t *testing.T) {
	var health model.HardwareHealthResponse
	contract.Fill(&health, metricsEnumSamples...)
	for i := range health.Rows {
		for j := range health.Rows[i].Sensors {
			health.Rows[i].Sensors[j].Class = string(metrics.TempClassDisk)
		}
	}
	for i := range health.Issues {
		health.Issues[i].Status = model.HardwareWarn // 要注意的项只会是 warn / crit
	}
	for i := range health.Machines.Issues {
		health.Machines.Issues[i].Status = model.HardwareWarn
	}
	h := NewObserveHandler(nil, metricsQueryStub{health: &health})

	rec := serveMetrics(t, h.MetricsHardware, "/api/v2/observe/metrics/hardware")
	contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/metrics/hardware", http.StatusOK, rec.Body.Bytes())
}

func (s metricsQueryStub) GetInfraSummary(context.Context, string) (*model.InfraSummary, error) {
	return s.summary, nil
}

// 基础设施概要：同上
func TestMetricsSummary_MatchesSpec(t *testing.T) {
	var summary model.InfraSummary
	contract.Fill(&summary, metricsEnumSamples...)
	h := NewObserveHandler(nil, metricsQueryStub{summary: &summary})

	rec := serveMetrics(t, h.MetricsSummary, "/api/v2/observe/metrics/summary")
	contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/metrics/summary", http.StatusOK, rec.Body.Bytes())
}

func (s metricsQueryStub) GetNodeDetail(context.Context, string, string) (*model.NodeDetailView, error) {
	return s.detail, nil
}

// 单个节点：同上
func TestMetricsNodeDetail_MatchesSpec(t *testing.T) {
	var detail model.NodeDetailView
	contract.Fill(&detail, metricsEnumSamples...)
	h := NewObserveHandler(nil, metricsQueryStub{detail: &detail})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v2/observe/metrics/nodes/node-1?cluster_id=c1", nil)
	req.SetPathValue("name", "node-1")
	h.MetricsNodeDetail(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/metrics/nodes/{name}", http.StatusOK, rec.Body.Bytes())
}

func (s metricsQueryStub) GetSignalFreshness(context.Context, string) (*model.FreshnessResponse, error) {
	return s.freshness, nil
}

// 数据有多新：五个信号都在、顶栏那一项有时间和没时间两种
func TestSignalFreshness_MatchesSpec(t *testing.T) {
	at, queued := "2026-12-02T10:00:00Z", 65.4
	for _, headAt := range []*string{&at, nil} {
		resp := &model.FreshnessResponse{
			Signals: []model.SignalFreshnessItem{
				{Signal: "metrics", LastDataAt: at, LagSeconds: 5, Status: model.FreshnessLive},
				{Signal: "traces", Status: model.FreshnessAbsent},
				{Signal: "logs", LastDataAt: at, LagSeconds: 30, Status: model.FreshnessLive,
					SilentServices: []model.SilentLogService{{Service: "shop/checkout", LastDataAt: at, UsualGapSeconds: 180}}},
				{Signal: "slo", LastDataAt: at, LagSeconds: 60, Status: model.FreshnessLive},
				{Signal: "k8s", LastDataAt: at, LagSeconds: 400, Status: model.FreshnessStale},
			},
			CollectorHealthy: true,
			Headline:         model.FreshnessHeadline{Status: model.FreshnessStale, At: headAt},
			Intake: &model.TelemetryIntake{Lost: []model.IntakeLoss{{Signal: "traces", Items: 512, FirstAt: at, LastAt: at}},
				Refused: []model.IntakeLoss{{Signal: "logs", Items: 7, FirstAt: at, LastAt: at}}, QueuePct: &queued, QueueFilling: true, Recent: true},
		}
		h := NewObserveHandler(nil, metricsQueryStub{freshness: resp})
		rec := serveMetrics(t, h.Freshness, "/api/v2/observe/freshness")
		contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/freshness", http.StatusOK, rec.Body.Bytes())
	}
}
