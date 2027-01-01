package observe

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/api/convert"
	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/intake/apmwindow"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	"AtlHyper/model/command"
)

const (
	// maxEnvLen env 参数最长多少（与指令参数的上限相同）
	maxEnvLen = 128
	// 点开一个接口列几个请求：最慢的、失败的各这么多；点了一根柱子时那一段里列这么多
	operationRequestRows    = 5
	operationRequestBarRows = 10
)

// envQueryParam 查询参数 env：不带 = nil（全部环境）；带了（含空值 env=，未标环境）= 指向它。超长时回 400、ok 为假
func envQueryParam(w http.ResponseWriter, q url.Values) (*string, bool) {
	if !q.Has("env") {
		return nil, true
	}
	v := q.Get("env")
	if len(v) > maxEnvLen {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "env 太长")
		return nil, false
	}
	return &v, true
}

// TracesOperations GET /api/v2/observe/traces/operations：每个接口一行，占用时间多的在前（sort 可以换一列）。
// 默认的 15 分钟读快照，其余时间窗经 Agent 查：与服务详情的接口表同一份结果（长的时间由各小时的统计合出来）
func (h *ObserveHandler) TracesOperations(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := handler.RequireClusterID(w, r)
	if !ok {
		return
	}
	group, ok := handler.EnvGroupParam(r)
	if !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, handler.EnvGroupInvalid)
		return
	}
	q := r.URL.Query()
	window, ttl, msg := traceWindow(q.Get("time_range"), q.Get("start_time"), q.Get("end_time"))
	if msg != "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, msg)
		return
	}
	if !convert.OperationSort(q.Get("sort")) {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "sort 只能是 requests、p50、p95、errors；不给时按一共占用的时间")
		return
	}
	snap, err := h.querySvc.GetSnapshot(r.Context(), clusterID)
	if err != nil {
		handler.WriteInternalError(w, "读取快照失败", err)
		return
	}
	otel := otelOf(snap)
	if window == nil && (otel == nil || otel.Unread(cluster.OTelSignalAPMServices)) {
		writeSnapshotMissing(w, nil)
		return
	}
	var rows []apm.OperationStats
	shown := model.WindowLast(int(apm.SnapshotWindow/time.Minute), time.Now())
	if window == nil && (len(otel.APMOperations) > 0 || len(otel.APMServices) == 0) {
		rows = otel.APMOperations
		if at, reused := otel.ReusedFrom(cluster.OTelSignalAPMOperations); reused {
			shown = model.WindowLast(int(apm.SnapshotWindow/time.Minute), at) // 沿用着上一份：到它查到的时刻为止，不是到现在
		}
	} else {
		if window == nil { // 有服务却没有一个接口：那一份快照没取到接口统计，现查
			window, ttl = snapshotWindow()
		}
		p := command.QueryTracesParams{SubAction: command.TraceListOperations, TimeWindow: *window}
		if err := h.queries.RunInto(r.Context(), clusterID, command.ActionQueryTraces, p, ttl, &rows); err != nil {
			writeQueryError(w, err)
			return
		}
		shown = dataWindowOf(*window, time.Now())
	}
	scope := apm.ServiceScope{EnvGroup: group}
	usual, err := h.usualSlowest(r.Context(), clusterID, otel, scope)
	if err != nil {
		handler.WriteInternalError(w, "读各服务平时的范围失败", err)
		return
	}
	out := convert.TraceOperations(rows, scope, model.MeteredIndexOf(otel), usual, q.Get("sort"))
	out.Window = shown
	handler.WriteJSON(w, http.StatusOK, out)
}

// usualSlowest 各服务平时最慢到多少毫秒：它的 P99 平时最高到多少（引擎的基线）；还没学好的不给
func (h *ObserveHandler) usualSlowest(ctx context.Context, clusterID string, otel *cluster.OTelSnapshot, scope apm.ServiceScope) (map[apm.ServiceRef]float64, error) {
	out := map[apm.ServiceRef]float64{}
	if otel == nil {
		return out, nil
	}
	for i := range otel.APMServices {
		s := &otel.APMServices[i]
		if !scope.Matches(s.Namespace, s.Environment) {
			continue
		}
		ranges, err := h.querySvc.ServiceUsualRanges(ctx, clusterID, s.Namespace, s.Name, &s.Environment)
		if err != nil {
			return nil, err
		}
		for _, rg := range ranges {
			if rg.Metric == aiops.MetricAPMP99Latency && !rg.Learning && rg.High > 0 {
				out[s.Ref()] = rg.High
			}
		}
	}
	return out, nil
}

// operationQuery 点开的是哪个接口、哪段时间；参数不对时已经回了 400，ok 为假
func operationQuery(w http.ResponseWriter, r *http.Request) (clusterID string, p command.QueryTracesParams, ttl time.Duration, ok bool) {
	q := r.URL.Query()
	clusterID = handler.ClusterIDFromQuery(r)
	if clusterID == "" || q.Get("service") == "" || q.Get("operation") == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "须给出 cluster_id、service 与 operation")
		return "", p, 0, false
	}
	env, ok := envQueryParam(w, q)
	if !ok {
		return "", p, 0, false
	}
	window, ttl, msg := traceWindow(q.Get("time_range"), q.Get("start_time"), q.Get("end_time"))
	if msg != "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, msg)
		return "", p, 0, false
	}
	if window == nil { // 快照里没有分布，照快照那么长现查
		window, ttl = snapshotWindow()
	}
	return clusterID, command.QueryTracesParams{Service: q.Get("service"), Namespace: q.Get("namespace"), Env: env, Operation: q.Get("operation"), TimeWindow: *window}, ttl, true
}

// operationSpread 一个接口的次数与耗时分布：分布图与「最慢的几个从多少毫秒找起」用同一份结果
func (h *ObserveHandler) operationSpread(ctx context.Context, clusterID string, p command.QueryTracesParams, ttl time.Duration) (*convert.OperationSpread, error) {
	p.SubAction = command.TraceOperationLatency
	var parts []apm.RequestStats
	if err := h.queries.RunInto(ctx, clusterID, command.ActionQueryTraces, p, ttl, &parts); err != nil {
		return nil, err
	}
	return convert.OperationSpreadOf(parts)
}

// OperationLatency GET /api/v2/observe/traces/operations/latency：一个接口的请求各花了多久
func (h *ObserveHandler) OperationLatency(w http.ResponseWriter, r *http.Request) {
	clusterID, p, ttl, ok := operationQuery(w, r)
	if !ok {
		return
	}
	spread, err := h.operationSpread(r.Context(), clusterID, p, ttl)
	if err != nil {
		writeQueryError(w, err)
		return
	}
	snap, err := h.querySvc.GetSnapshot(r.Context(), clusterID)
	if err != nil {
		handler.WriteInternalError(w, "读取快照失败", err)
		return
	}
	ref := apm.ServiceRef{Namespace: p.Namespace, Name: p.Service}
	if p.Env != nil {
		ref.Environment = *p.Env
	}
	handler.WriteJSON(w, http.StatusOK, convert.OperationLatency(spread, model.MeteredIndexOf(otelOf(snap))[ref]))
}

// OperationRequests GET /api/v2/observe/traces/operations/requests：一个接口最慢的几个请求与失败的几个；
// 给了 min_ms 与 max_ms 时只给那一段耗时里最慢的几个
func (h *ObserveHandler) OperationRequests(w http.ResponseWriter, r *http.Request) {
	clusterID, p, ttl, ok := operationQuery(w, r)
	if !ok {
		return
	}
	from, to, ok := durationSlice(w, r.URL.Query())
	if !ok {
		return
	}
	spread, err := h.operationSpread(r.Context(), clusterID, p, ttl)
	if err != nil {
		writeQueryError(w, err)
		return
	}
	p.SubAction = command.TraceOperationRequests
	slowest, failed := p, p
	slowest.Limit, slowest.MinDurationMs, slowest.MaxDurationMs = operationRequestBarRows, from, to
	if to == 0 { // 分布里已经知道最慢的几个从多少毫秒起：只读那几个，不把整段的请求都排一遍
		slowest.Limit, slowest.MinDurationMs = operationRequestRows, spread.SlowestFromMs(operationRequestRows)
	}
	failed.Limit, failed.FailedOnly = operationRequestRows, true
	var slowRows, failedRows []apm.OperationRequest
	var slowErr, failedErr error
	var wg sync.WaitGroup
	if spread.Received > 0 {
		wg.Go(func() {
			slowErr = h.queries.RunInto(r.Context(), clusterID, command.ActionQueryTraces, slowest, ttl, &slowRows)
		})
	}
	if spread.Failed > 0 && to == 0 { // 一个失败的都没有时不查
		wg.Go(func() {
			failedErr = h.queries.RunInto(r.Context(), clusterID, command.ActionQueryTraces, failed, ttl, &failedRows)
		})
	}
	wg.Wait()
	for _, err := range []error{slowErr, failedErr} {
		if err != nil {
			writeQueryError(w, err)
			return
		}
	}
	handler.WriteJSON(w, http.StatusOK, model.OperationRequests{Slowest: convert.OperationRequests(slowRows, spread), Failed: convert.OperationRequests(failedRows, spread)})
}

// durationSlice 只看哪一段耗时（min_ms、max_ms 一起给；都不给为 0、0）；写法不对时已经回了 400，ok 为假
func durationSlice(w http.ResponseWriter, q url.Values) (from, to float64, ok bool) {
	if !q.Has("min_ms") && !q.Has("max_ms") {
		return 0, 0, true
	}
	from, err1 := strconv.ParseFloat(q.Get("min_ms"), 64)
	to, err2 := strconv.ParseFloat(q.Get("max_ms"), 64)
	if err1 != nil || err2 != nil || from < 0 || !(to > from) || to > maxDurationMs {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "min_ms 与 max_ms 要一起给，且 max_ms 大于 min_ms")
		return 0, 0, false
	}
	return from, to, true
}

// snapshotWindow 照快照那么长的一段，现查时用
func snapshotWindow() (*command.TimeWindow, time.Duration) {
	minutes := int(apm.SnapshotWindow / time.Minute)
	return &command.TimeWindow{Since: fmt.Sprintf("%dm", minutes)}, apmwindow.CacheTTL(minutes)
}

// maxDurationMs 一段耗时最多到多少（365 天）：再大换成纳秒会溢出
const maxDurationMs = 365 * 24 * 3600 * 1000

func otelOf(snap *cluster.ClusterSnapshot) *cluster.OTelSnapshot {
	if snap == nil {
		return nil
	}
	return snap.OTel
}

// traceWindow 时间参数 → 指令的时间窗；默认（不给或 15m）返回 nil，表示读快照（规则在 apmwindow，AI 的 query_service 同一处）
func traceWindow(timeRange, start, end string) (*command.TimeWindow, time.Duration, string) {
	return apmwindow.Window(timeRange, start, end)
}
