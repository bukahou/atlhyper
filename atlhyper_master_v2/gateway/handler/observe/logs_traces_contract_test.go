package observe

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

// outputOps Agent 按子动作给出填满的结果
type outputOps struct{ outputs map[string]string }

func (o outputOps) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	sub, _ := req.Params["sub_action"].(string)
	return &command.Result{Success: true, Output: o.outputs[req.Action+"/"+sub]}, nil
}

type otelQueryStub struct {
	ObserveQuery
	otel *cluster.OTelSnapshot
	err  error
}

func (s otelQueryStub) GetOTelSnapshot(context.Context, string) (*cluster.OTelSnapshot, error) {
	return s.otel, s.err
}

func filled[T any](t *testing.T, v *T, fix func(*T)) string {
	t.Helper()
	contract.Fill(v)
	if fix != nil {
		fix(v)
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// 日志列表、直方图、摘要，链路列表（两条路）、相关性的响应与规格一致
func TestLogsAndTraces_MatchSpec(t *testing.T) {
	clientErrors := func(list *[]apm.TraceSummary) {
		for i := range *list {
			(*list)[i].ErrorClass = apm.ErrorClassClient
		}
	}
	var queryResult logmodel.QueryResult
	var histogram logmodel.HistogramResult
	var traces []apm.TraceSummary
	var correlation apm.CorrelationResult
	ops := outputOps{outputs: map[string]string{
		command.ActionQueryLogs + "/" + command.LogsList: filled(t, &queryResult, func(q *logmodel.QueryResult) {
			for i := range q.Logs {
				q.Logs[i].Level = logmodel.LevelOf(q.Logs[i].Severity)
				q.Logs[i].Attributes = map[string]string{"method": "GET", "path": "/orders", "status": "503", "duration_ms": "5"}
			}
		}),
		command.ActionQueryLogs + "/" + command.LogsHistogram:     filled(t, &histogram, nil),
		command.ActionQueryTraces + "/" + command.TraceListTraces: filled(t, &traces, clientErrors),
		command.ActionQueryTraces + "/" + command.TraceCorrelations: filled(t, &correlation, func(c *apm.CorrelationResult) {
			c.Mode = apm.CorrelationModeLatency
			for i := range c.Items {
				c.Items[i].Impact = apm.CorrelationImpactHigh
			}
		}),
	}}
	var summary logmodel.Summary
	contract.Fill(&summary)
	var recent []apm.TraceSummary
	contract.Fill(&recent)
	clientErrors(&recent)
	h := NewObserveHandler(ops, otelQueryStub{otel: &cluster.OTelSnapshot{LogsSummary: &summary, RecentTraces: recent}})

	serve := func(handle http.HandlerFunc, method, target, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: middleware.RoleViewer}))
		rec := httptest.NewRecorder()
		handle(rec, req)
		return rec
	}
	cases := []struct {
		method, path, target, body string
		handle                     http.HandlerFunc
	}{
		{http.MethodPost, "/api/v2/observe/logs/query", "/api/v2/observe/logs/query", `{"cluster_id":"c1","since":"1h","limit":50}`, h.LogsQuery},
		{http.MethodGet, "/api/v2/observe/logs/histogram", "/api/v2/observe/logs/histogram?cluster_id=c1&since=1h", "", h.LogsHistogram},
		{http.MethodGet, "/api/v2/observe/logs/summary", "/api/v2/observe/logs/summary?cluster_id=c1", "", h.LogsSummary},
		{http.MethodGet, "/api/v2/observe/traces", "/api/v2/observe/traces?cluster_id=c1&time_range=1h", "", h.TracesList},
		{http.MethodGet, "/api/v2/observe/traces", "/api/v2/observe/traces?cluster_id=c1", "", h.TracesList},
		{http.MethodGet, "/api/v2/observe/traces/correlations", "/api/v2/observe/traces/correlations?cluster_id=c1&service=shop&mode=latency", "", h.TracesCorrelations},
	}
	for _, c := range cases {
		rec := serve(c.handle, c.method, c.target, c.body)
		if rec.Code != http.StatusOK {
			t.Errorf("%s：%d %s", c.target, rec.Code, rec.Body)
			continue
		}
		contract.AssertResponse(t, c.method, c.path, http.StatusOK, rec.Body.Bytes())
	}

	// 两条路给同一种形状
	var viaAgent struct {
		Data struct {
			Traces []apm.TraceSummary `json:"traces"`
			Total  int                `json:"total"`
		} `json:"data"`
	}
	rec := serve(h.TracesList, http.MethodGet, "/api/v2/observe/traces?cluster_id=c1&time_range=1h", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &viaAgent); err != nil || viaAgent.Data.Total != len(traces) || len(viaAgent.Data.Traces) != len(traces) {
		t.Errorf("经 Agent 的链路列表应包成 {traces, total}：%s", rec.Body)
	}

	// 请求体里带子动作等多余的键：拒绝
	rec = serve(h.LogsQuery, http.MethodPost, "/api/v2/observe/logs/query", `{"cluster_id":"c1","sub_action":"histogram"}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("多余的键应 400，得到 %d", rec.Code)
	}
	contract.AssertValid(t, http.MethodPost, "/api/v2/observe/logs/query", rec.Code, rec.Body.Bytes())
}

// 读快照出错是 500，不是「还没数据」；没有快照是 404 no_snapshot
func TestSnapshotMissing_SeparatesFailureFromAbsence(t *testing.T) {
	for _, c := range []struct {
		stub otelQueryStub
		want int
	}{
		{otelQueryStub{err: errors.New("store down")}, http.StatusInternalServerError},
		{otelQueryStub{}, http.StatusNotFound},
	} {
		for path, handle := range map[string]http.HandlerFunc{
			"/api/v2/observe/logs/summary": NewObserveHandler(outputOps{}, c.stub).LogsSummary,
			"/api/v2/observe/traces":       NewObserveHandler(outputOps{}, c.stub).TracesList,
		} {
			rec := httptest.NewRecorder()
			handle(rec, httptest.NewRequest(http.MethodGet, path+"?cluster_id=c1", nil))
			if rec.Code != c.want {
				t.Errorf("%s：%d，want %d", path, rec.Code, c.want)
				continue
			}
			contract.AssertValid(t, http.MethodGet, path, rec.Code, rec.Body.Bytes())
		}
	}
}

// 服务时序：读预聚合与经 Agent 查 ClickHouse 两条路给同一种形状；链路详情与规格一致
func TestServiceSeriesAndTraceDetail_MatchSpec(t *testing.T) {
	var detail apm.TraceDetail
	ops := outputOps{outputs: map[string]string{
		command.ActionQueryTraces + "/" + command.TraceServiceSeries: `{"service":"shop","points":[{"timestamp":"2026-12-02T03:00:00Z","rps":1,"successRate":0.99,"avgMs":10,"p50Ms":8,"p95Ms":20,"p99Ms":30,"errorCount":1}]}`,
		command.ActionQueryTraceDetail + "/": filled(t, &detail, func(d *apm.TraceDetail) {
			for i := range d.Spans {
				if d.Spans[i].Error != nil {
					d.Spans[i].Error.Source = "span_event"
				}
			}
			for _, id := range []string{"r1", "r2", "r3"} {
				repeated := d.Spans[0]
				repeated.SpanId, repeated.ParentSpanId, repeated.StatusCode, repeated.Error = id, "x", "Unset", nil
				d.Spans = append(d.Spans, repeated)
			}
		}),
	}}
	snap := &cluster.OTelSnapshot{
		APMServices:   []apm.APMService{{Name: "shop", Namespace: "prod"}},
		APMTimeSeries: []cluster.APMServiceTimeSeries{{ServiceName: "shop", Namespace: "prod", Points: []cluster.APMTimePoint{{Timestamp: time.Now().Add(-time.Minute), RPS: 1, SuccessRate: 1, P50Ms: 5, P95Ms: 9, P99Ms: 12}}}},
	}
	h := NewObserveHandler(ops, otelQueryStub{otel: snap})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/observe/traces/services/{name}/series", h.APMServiceSeries)
	mux.HandleFunc("GET /api/v2/observe/traces/{id}", h.TracesDetail)
	var shapes []map[string]any
	for _, target := range []string{
		"/api/v2/observe/traces/services/shop/series?cluster_id=c1&minutes=30",  // 预聚合
		"/api/v2/observe/traces/services/shop/series?cluster_id=c1&minutes=180", // ClickHouse
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s：%d %s", target, rec.Code, rec.Body)
		}
		contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/traces/services/{name}/series", http.StatusOK, rec.Body.Bytes())
		var body struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		shapes = append(shapes, body.Data)
	}
	if shapes[0]["namespace"] != "prod" || shapes[1]["namespace"] != "prod" {
		t.Errorf("两条路都要带命名空间：%v / %v", shapes[0]["namespace"], shapes[1]["namespace"])
	}

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/traces/abc123?cluster_id=c1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("trace detail：%d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/observe/traces/{id}", http.StatusOK, rec.Body.Bytes())
	// 挨着的同一种小调用由后端收好
	if !strings.Contains(rec.Body.String(), `"runs":[{"first":"r1","count":3,`) {
		t.Errorf("没有给出收成一行的几步：%s", rec.Body)
	}
}

// 旧版 Agent 在没有日志时把纪元起点当作最新时间：照 null 给出去，不改快照里的原件
func TestLogsSummary_EpochLatestAtIsNull(t *testing.T) {
	epoch := time.Unix(0, 0).UTC()
	summary := logmodel.Summary{SeverityCounts: map[string]int64{}, TopServices: []logmodel.ServiceCount{}, LatestAt: &epoch}
	h := NewObserveHandler(outputOps{}, otelQueryStub{otel: &cluster.OTelSnapshot{LogsSummary: &summary}})
	rec := httptest.NewRecorder()
	h.LogsSummary(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/logs/summary?cluster_id=c1", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"latestAt":null`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if summary.LatestAt != &epoch {
		t.Error("快照里的原件不该被改")
	}
}
