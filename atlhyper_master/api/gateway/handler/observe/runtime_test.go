package observe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// runtimeOps 记下发出的参数，回一份运行时指标
type runtimeOps struct {
	params map[string]any
	data   apm.RuntimeData
}

func (o *runtimeOps) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	o.params = req.Params
	b, _ := json.Marshal(o.data)
	return &command.Result{Success: true, Output: string(b)}, nil
}

// snapQuery 只给快照（运行时页签要它数这个服务的 Pod）与服务的平时范围
type snapQuery struct {
	service.QueryOTel
	service.QueryHistory
	snap   *cluster.ClusterSnapshot
	ranges []model.ServiceMetricRange
}

func (q snapQuery) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return q.snap, nil
}

func (q snapQuery) ServiceUsualRanges(context.Context, string, string, string, *string) ([]model.ServiceMetricRange, error) {
	return q.ranges, nil
}

func serveRuntime(ops *runtimeOps, path string) *httptest.ResponseRecorder {
	snap := &cluster.ClusterSnapshot{}
	snap.Pods = []cluster.Pod{{Summary: cluster.PodSummary{Name: "c-0", Namespace: "shop", OwnerKind: "StatefulSet", OwnerName: "checkout"}}}
	h := NewObserveHandler(ops, snapQuery{snap: snap, ranges: []model.ServiceMetricRange{
		{Metric: "runtime_goroutines", Unit: "count", Baseline: 40, Low: 34, High: 46, Samples: 500, LearnAfter: 100},
		{Metric: "runtime_heap_bytes", Unit: "bytes", Baseline: 2e8, Low: 1.7e8, High: 2.3e8, Learning: true, Samples: 40, LearnAfter: 100},
	}})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/observe/runtime/{namespace}/{service}", h.ServiceRuntime)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestServiceRuntime_Response(t *testing.T) {
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	pt := func(v float64) []apm.RuntimeValue { return []apm.RuntimeValue{{At: at, Value: v}} }
	ops := &runtimeOps{data: apm.RuntimeData{
		StepSeconds: 60, Language: apm.RuntimeLangJVM, Pods: []string{"c-0"},
		Series: []apm.RuntimeSeries{
			{Metric: apm.RuntimeGoroutines, Points: pt(40)}, {Metric: apm.RuntimeHeapBytes, Points: pt(2e8)},
			{Metric: apm.RuntimePoolUsed, Pool: "orders", Points: pt(10)}, {Metric: apm.RuntimePoolMax, Pool: "orders", Points: pt(10)},
			{Metric: apm.RuntimePoolPending, Pool: "orders", Points: pt(3)},
		},
		Quantiles:      []apm.RuntimeQuantile{{Metric: apm.RuntimeGCPause, P95: 3, P99: 8, Count: 5}, {Metric: apm.RuntimePoolWait, Pool: "orders", P95: 900, P99: 1200, Count: 9}},
		QuantileSeries: []apm.RuntimeSeries{{Metric: apm.RuntimeGCPause, Points: pt(8)}},
	}}
	rec := serveRuntime(ops, "/api/v2/observe/runtime/shop/checkout?cluster_id=c1&from=2026-12-01T02:00:07Z&to=2026-12-01T03:00:09Z")
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	// 运行时的结论没有按钮
	contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/runtime/{namespace}/{service}", http.StatusOK, rec.Body.Bytes(),
		"insight.actions[].code", "insight.actions[].target", "insight.actions[].target.kind", "insight.actions[].target.ref", "insight.actions[].target.name")
	if ops.params["service"] != "checkout" || ops.params["namespace"] != "shop" || ops.params["start_time"] != "2026-12-01T02:00:00Z" || ops.params["end_time"] != "2026-12-01T03:00:00Z" {
		t.Errorf("起止按 15 秒取整：%v", ops.params)
	}
	var out model.ServiceRuntime
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if !out.Instrumented || out.Pods.Total != 1 || out.Pools[0].State != model.RuntimePoolSaturated {
		t.Errorf("%+v", out)
	}
	if out.GoroutinesBand == nil || out.GoroutinesBand.High != 46 || out.HeapBytesBand == nil || !out.HeapBytesBand.Learning {
		t.Errorf("两条曲线的平时范围取服务的基线：%+v %+v", out.GoroutinesBand, out.HeapBytesBand)
	}

	empty := serveRuntime(&runtimeOps{}, "/api/v2/observe/runtime/shop/checkout?cluster_id=c1")
	var none model.ServiceRuntime
	if err := json.Unmarshal(empty.Body.Bytes(), &none); err != nil || none.Instrumented || none.Reason != model.RuntimeNoMetrics || none.Pools == nil {
		t.Errorf("没上报：%s", empty.Body)
	}
	if bad := serveRuntime(&runtimeOps{}, "/api/v2/observe/runtime/shop/checkout"); bad.Code != http.StatusBadRequest {
		t.Errorf("缺 cluster_id：%d", bad.Code)
	}
}

// 带了 env 才按环境查（带空值 = 未标环境）；不带时指令里没有这一项（全部环境，与以前一样）
func TestServiceRuntime_Env(t *testing.T) {
	for q, want := range map[string]any{"": nil, "&env=": "", "&env=prod": "prod"} {
		ops := &runtimeOps{}
		if rec := serveRuntime(ops, "/api/v2/observe/runtime/shop/checkout?cluster_id=c1"+q); rec.Code != http.StatusOK {
			t.Fatalf("%q：%d %s", q, rec.Code, rec.Body)
		}
		got, has := ops.params["env"]
		if (want == nil) == has || (want != nil && got != want) {
			t.Errorf("%q：%v %v", q, got, has)
		}
	}
	if rec := serveRuntime(&runtimeOps{}, "/api/v2/observe/runtime/shop/checkout?cluster_id=c1&env="+strings.Repeat("x", 129)); rec.Code == http.StatusOK {
		t.Error("env 超长应当不认")
	}
}
