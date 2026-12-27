package observe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// problemOps 按要哪一种（problem）给链路
type problemOps struct {
	mu   sync.Mutex
	rows map[string][]apm.TraceSummary
	sent []map[string]any
}

func (o *problemOps) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.sent = append(o.sent, req.Params)
	kind, _ := req.Params["problem"].(string)
	b, _ := json.Marshal(o.rows[kind])
	return &command.Result{Success: true, Output: string(b)}, nil
}

// usualStub 服务的 P99 平时最高到多少
type usualStub struct {
	otelStub
	high     map[string]float64
	learning map[string]bool
}

func (s usualStub) ServiceUsualRanges(_ context.Context, _, _, name string, _ *string) ([]model.ServiceMetricRange, error) {
	return []model.ServiceMetricRange{{Metric: aiops.MetricAPMP99Latency, High: s.high[name], Learning: s.learning[name]}}, nil
}

func problemsOf(t *testing.T, ops *problemOps, query string) (int, traceList) {
	t.Helper()
	svc := usualStub{otelStub: otelStub{otel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
		{Name: "checkout", Namespace: "shop", Environment: "prod"}, {Name: "web", Namespace: "shop", Environment: "prod"}, {Name: "fresh", Namespace: "shop", Environment: "prod"},
	}}}, high: map[string]float64{"checkout": 300, "web": 120, "fresh": 5}, learning: map[string]bool{"fresh": true}}
	rec := httptest.NewRecorder()
	NewObserveHandler(ops, svc).TracesList(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/traces?cluster_id=c1&problems=true&limit=200"+query, nil))
	var out traceListResponse
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
	}
	return rec.Code, out.Data
}

func trace(id string, ms float64, bad bool, services ...string) apm.TraceSummary {
	return apm.TraceSummary{TraceId: id, DurationMs: ms, HasError: bad, Services: services, RootService: services[0]}
}

// 不选服务：失败的在前，然后是比平时慢的，只有调用方的问题的（再慢）排最后；同一条不列两遍；旧版 Agent 不认条件、多给的不算
func TestTracesList_ProblemsFirst(t *testing.T) {
	returned := trace("ai", 60000, true, "watcher")
	returned.ErrorClass = apm.ErrorClassClient
	ops := &problemOps{rows: map[string][]apm.TraceSummary{
		command.TraceProblemFailed: {returned, trace("f1", 900, true, "web", "checkout"), trace("f2", 20, true, "web"), trace("ok", 5, false, "web")},
		command.TraceProblemSlow:   {trace("f1", 900, true, "web", "checkout"), trace("s1", 500, false, "web", "checkout"), trace("normal", 80, false, "web")},
	}}
	code, got := problemsOf(t, ops, "&time_range=1h")
	if code != http.StatusOK || got.Pick != tracePickProblems {
		t.Fatalf("%d %+v", code, got)
	}
	ids := []string{}
	for _, x := range got.Traces {
		ids = append(ids, x.TraceId)
	}
	if !slices.Equal(ids, []string{"f1", "f2", "s1", "ai"}) {
		t.Errorf("%v", ids)
	}
	if got.Traces[0].SlowerThanUsual || !got.Traces[2].SlowerThanUsual {
		t.Errorf("哪几条是比平时慢的：%+v", got.Traces)
	}
	if len(ops.sent) != 2 {
		t.Fatalf("有问题的就不再查最慢的：%d 次", len(ops.sent))
	}
	for _, p := range ops.sent {
		if p["since"] != "60m" || p["sort"] != command.TraceSortDurationDesc {
			t.Errorf("时间窗与排序：%v", p)
		}
		if lines, _ := p["slow_over"].([]any); p["problem"] == command.TraceProblemSlow && len(lines) != 2 {
			t.Errorf("还没学好的不给线：%v", lines)
		}
	}
}

// 都没有问题：列最慢的，并说明这是最慢的
func TestTracesList_ProblemsFallBackToSlowest(t *testing.T) {
	ops := &problemOps{rows: map[string][]apm.TraceSummary{"": {trace("a", 80, false, "web")}}}
	code, got := problemsOf(t, ops, "")
	if code != http.StatusOK || got.Pick != tracePickSlowest || len(got.Traces) != 1 || got.Traces[0].SlowerThanUsual {
		t.Errorf("%d %+v", code, got)
	}
	if len(ops.sent) != 3 || ops.sent[0]["since"] != "15m" {
		t.Errorf("默认的 15 分钟：%v", ops.sent)
	}
}

// 与选服务一起给说不通
func TestTracesList_ProblemsNeedNoService(t *testing.T) {
	if code, _ := problemsOf(t, &problemOps{}, "&service=web"); code != http.StatusBadRequest {
		t.Errorf("%d", code)
	}
}
