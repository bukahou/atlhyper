package observe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	"AtlHyper/model/command"
)

type otelStub struct {
	ObserveQuery
	otel *cluster.OTelSnapshot
}

func (s otelStub) GetOTelSnapshot(context.Context, string) (*cluster.OTelSnapshot, error) {
	return s.otel, nil
}

func (s otelStub) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return &cluster.ClusterSnapshot{OTel: s.otel}, nil
}

// 快照到了但最近没有链路：200 + 空列表（不是 404「数据尚未就绪」，页面才不会显示「没取到」）
func TestTracesList_SnapshotWithoutTracesIsEmpty(t *testing.T) {
	h := NewObserveHandler(nil, otelStub{otel: &cluster.OTelSnapshot{}})
	rec := httptest.NewRecorder()
	h.TracesList(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/traces?cluster_id=c1", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"traces":[]`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

// 最近的请求没查到、也没有上一份可沿用：照快照那么长的时间现查，不说成没有请求
func TestTracesList_UnreadIsNotEmpty(t *testing.T) {
	station := &operationsStation{}
	h := NewObserveHandler(station, otelStub{otel: &cluster.OTelSnapshot{StaleSignals: []cluster.StaleKind{{Kind: cluster.OTelSignalRecentTraces, Unavailable: true}}}})
	h.TracesList(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v2/observe/traces?cluster_id=c1", nil))
	if len(station.asked) != 1 || station.asked[0].Since != "15m" {
		t.Errorf("应照 15 分钟现查一次：%+v", station.asked)
	}
}

// 接口统计沿用着上一份：写的那段时间到那一份查到的时刻为止，不写成到现在
func TestTracesOperations_ReusedKeepsItsTime(t *testing.T) {
	at := time.Now().Add(-40 * time.Minute).UTC().Truncate(time.Second)
	otel := &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "checkout", Namespace: "shop"}}, APMOperations: []apm.OperationStats{operationRow("GET /cart", 10, 0, 5, 9)},
		StaleSignals: []cluster.StaleKind{{Kind: cluster.OTelSignalAPMOperations, LastSuccessAt: at}}}
	var got model.TraceOperations
	getOperations(t, NewObserveHandler(&operationsStation{}, operationsQuery{otelStub{otel: otel}}).TracesOperations, operationsPath, "cluster_id=c1", http.StatusOK, &got)
	if len(got.Operations) != 1 || !got.Window.To.Equal(at) || got.Window.Minutes != 15 {
		t.Errorf("应写 %v 为止的 15 分钟：%+v", at, got.Window)
	}
}

// operationsQuery 一份快照，与一个学好了平时范围的服务
type operationsQuery struct{ otelStub }

func (q operationsQuery) ServiceUsualRanges(_ context.Context, _, namespace, name string, env *string) ([]model.ServiceMetricRange, error) {
	if name != "checkout" {
		return []model.ServiceMetricRange{{Metric: aiops.MetricAPMP99Latency, High: 50, Learning: true}}, nil
	}
	return []model.ServiceMetricRange{{Metric: aiops.MetricAPMP99Latency, High: 900}}, nil
}

// operationsStation 假的 Station：记下收到的查询，按子动作回
type operationsStation struct {
	mu    sync.Mutex
	asked []command.QueryTracesParams
	parts []apm.RequestStats
}

func (o *operationsStation) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	var p command.QueryTracesParams
	if err := command.ParseParams(req.Params, &p); err != nil {
		return nil, err
	}
	o.mu.Lock()
	o.asked = append(o.asked, p)
	o.mu.Unlock()
	var out any
	switch p.Action() {
	case command.TraceListOperations:
		out = []apm.OperationStats{{ServiceName: "checkout", Namespace: "shop", OperationName: "POST /orders", SpanCount: 7, SuccessRate: 1, AvgDurationMs: 3}}
	case command.TraceOperationLatency:
		out = o.parts
	case command.TraceOperationRequests:
		out = []apm.OperationRequest{{TraceID: "t1", DurationMs: 5000, Failed: p.FailedOnly, Status: "504"}, {TraceID: "t2", DurationMs: 10}}
	}
	raw, err := json.Marshal(out)
	return &command.Result{Success: true, Output: string(raw)}, err
}

func operationRow(name string, count, errors int64, avg, p95 float64) apm.OperationStats {
	return apm.OperationStats{ServiceName: "checkout", Namespace: "shop", OperationName: name, SpanCount: count, ErrorCount: errors, SuccessRate: 1 - float64(errors)/float64(count), AvgDurationMs: avg, P50Ms: avg, P95Ms: p95}
}

func getOperations(t *testing.T, serve http.HandlerFunc, path, query string, code int, out any) []byte {
	t.Helper()
	rec := httptest.NewRecorder()
	serve(rec, httptest.NewRequest(http.MethodGet, path+"?"+query, nil))
	if rec.Code != code {
		t.Fatalf("%s?%s：%d %s", path, query, rec.Code, rec.Body)
	}
	if code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
	return rec.Body.Bytes()
}

const operationsPath = "/api/v2/observe/traces/operations"

func TestTracesOperations_WindowAndEnvironment(t *testing.T) {
	dev := operationRow("GET /cart", 10, 0, 5, 9)
	dev.Environment = "dev"
	learning := operationRow("GET /", 1, 0, 1, 60)
	learning.ServiceName = "gateway"
	otel := &cluster.OTelSnapshot{
		APMServices:   []apm.APMService{{Name: "gateway", Namespace: "shop"}, {Name: "checkout", Namespace: "shop"}, {Name: "checkout", Namespace: "shop", Environment: "dev"}},
		APMOperations: []apm.OperationStats{operationRow("GET /cart", 1000, 0, 5, 1200), operationRow("POST /orders", 100, 3, 200, 800), dev, learning},
	}
	station := &operationsStation{}
	h := NewObserveHandler(station, operationsQuery{otelStub{otel: otel}})
	otel.APMOperations[0].Weight = 2
	var got model.TraceOperations
	body := getOperations(t, h.TracesOperations, operationsPath, "cluster_id=c1&env_group=production", http.StatusOK, &got)
	contract.AssertResponse(t, http.MethodGet, operationsPath, http.StatusOK, body)
	if len(got.Operations) != 3 || got.Operations[0].Name != "POST /orders" || got.Failed != 1 || got.Slow != 1 || got.Window.Minutes != 15 || len(station.asked) != 0 {
		t.Errorf("默认的 15 分钟读快照、只要这一组环境、占用时间多的在前：%+v（向 Station 问了 %d 次）", got, len(station.asked))
	}
	if o := got.Operations[1]; !o.Slow || o.UsualMs == nil || *o.UsualMs != 900 {
		t.Errorf("P95 1200 毫秒、平时最慢 900：%+v", o)
	}
	if o := got.Operations[2]; o.Slow || o.UsualMs != nil {
		t.Errorf("平时什么样还在学，不拿来比：%+v", o)
	}
	getOperations(t, h.TracesOperations, operationsPath, "cluster_id=c1&time_range=7d", http.StatusOK, &got)
	if len(got.Operations) != 1 || got.Operations[0].Requests != 7 || got.Window.Minutes != 7*24*60 {
		t.Errorf("别的时间现查：%+v", got)
	}
	// 有服务、没有一个接口：那一份快照没取到接口统计，不能说成没有请求
	otel.APMOperations = nil
	getOperations(t, h.TracesOperations, operationsPath, "cluster_id=c1", http.StatusOK, &got)
	if len(got.Operations) != 1 || got.Window.Minutes != 15 {
		t.Errorf("快照里没有接口统计时照快照那么长现查：%+v", got)
	}
	getOperations(t, h.TracesOperations, operationsPath, "", http.StatusBadRequest, nil)
	getOperations(t, h.TracesOperations, operationsPath, "cluster_id=c1&time_range=xx", http.StatusBadRequest, nil)
	none := NewObserveHandler(station, operationsQuery{})
	getOperations(t, none.TracesOperations, operationsPath, "cluster_id=c1", http.StatusNotFound, nil)
}

// spreadOf 每个耗时（毫秒）各一个请求，其中 failed 个失败
func spreadOf(t *testing.T, failed int64, ms ...float64) []apm.RequestStats {
	t.Helper()
	var out []apm.RequestStats
	for _, v := range ms {
		ns := uint64(v * 1e6)
		h, err := apm.EncodeLatencyCounts([]uint16{apm.LatencyBucketOf(ns)}, []uint64{1})
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, apm.RequestStats{Count: 1, SumNs: ns, MinNs: ns, MaxNs: ns, Latency: h})
	}
	if len(out) > 0 {
		out[0].Errors = failed
	}
	return out
}

func TestOperationRequests_AsksOnlyForTheSlowest(t *testing.T) {
	ms := append(slices.Repeat([]float64{10}, 90), 300, 310, 320, 330, 340, 900, 1000, 2000, 3000, 5000)
	station := &operationsStation{parts: spreadOf(t, 2, ms...)}
	for i := range station.parts { // 两个里送来一个
		station.parts[i].Estimated = 2
	}
	h := NewObserveHandler(station, operationsQuery{})
	const one = "cluster_id=c1&service=checkout&namespace=shop&env=&operation=POST%20%2Forders&time_range=7d"
	var spread model.OperationLatency
	body := getOperations(t, h.OperationLatency, operationsPath+"/latency", one, http.StatusOK, &spread)
	contract.AssertResponse(t, http.MethodGet, operationsPath+"/latency", http.StatusOK, body)
	if spread.Requests != 200 || len(spread.Bars) < 5 || spread.MaxMs != 5000 {
		t.Fatalf("分布 %+v", spread)
	}
	var got model.OperationRequests
	body = getOperations(t, h.OperationRequests, operationsPath+"/requests", one, http.StatusOK, &got)
	contract.AssertResponse(t, http.MethodGet, operationsPath+"/requests", http.StatusOK, body)
	if len(got.Slowest) != 2 || !got.Slowest[0].Slow || got.Slowest[1].Slow || len(got.Failed) != 2 || !got.Failed[0].Failed || got.Failed[0].Status != "504" {
		t.Errorf("%+v", got)
	}
	asked := map[bool]command.QueryTracesParams{}
	latency := 0
	for _, p := range station.asked {
		if p.Action() == command.TraceOperationLatency {
			latency++
			continue
		}
		asked[p.FailedOnly] = p
		if p.Service != "checkout" || p.Namespace != "shop" || p.Env == nil || *p.Env != "" || p.Operation != "POST /orders" || p.Since != "10080m" {
			t.Errorf("问的不是点开的那一个：%+v", p)
		}
	}
	if latency != 1 {
		t.Errorf("分布查了 %d 次，图与清单该用同一份", latency)
	}
	if from := asked[false].MinDurationMs; from < 800 || from > 900 || asked[false].Limit != 5 {
		t.Errorf("最慢的 5 个从 900 毫秒起，不把整段的请求都排一遍：%+v", asked[false])
	}

	// 点了一根柱子：只要那一段的
	station.asked = nil
	getOperations(t, h.OperationRequests, operationsPath+"/requests", one+"&min_ms=300.5&max_ms=350", http.StatusOK, &got)
	if len(got.Failed) != 0 || len(station.asked) != 1 || station.asked[0].MinDurationMs != 300.5 || station.asked[0].MaxDurationMs != 350 || station.asked[0].FailedOnly {
		t.Errorf("只要那一段的：%+v %+v", got, station.asked)
	}
	for _, bad := range []string{"&min_ms=5", "&min_ms=9&max_ms=3", "&min_ms=1&max_ms=NaN", "&min_ms=0&max_ms=1e300"} {
		getOperations(t, h.OperationRequests, operationsPath+"/requests", one+bad, http.StatusBadRequest, nil)
	}
	getOperations(t, h.OperationLatency, operationsPath+"/latency", "cluster_id=c1&service=checkout", http.StatusBadRequest, nil)
}

// 一个请求都没有、一个失败的都没有时，不去找
func TestOperationRequests_NothingToFind(t *testing.T) {
	const one = "cluster_id=c1&service=checkout&operation=run"
	for name, c := range map[string]struct {
		parts []apm.RequestStats
		asks  int
	}{"没有请求": {nil, 1}, "没有失败的": {spreadOf(t, 0, 10, 20), 2}} {
		station := &operationsStation{parts: c.parts}
		h := NewObserveHandler(station, operationsQuery{})
		var got model.OperationRequests
		getOperations(t, h.OperationRequests, operationsPath+"/requests", one, http.StatusOK, &got)
		if len(station.asked) != c.asks || got.Failed == nil || len(got.Failed) != 0 {
			t.Errorf("%s：问了 %d 次，应为 %d；%+v", name, len(station.asked), c.asks, got)
		}
	}
}
