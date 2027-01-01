// atlhyper_master_v2/gateway/handler/observe_apm.go
// APM 信号域 Handler 方法（Traces / Services / Stats / TimeSeries）
package observe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/services/tracesteps"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// TracesList GET /api/v2/observe/traces
// 默认 15m 从快照直读；自定义时间走 Command/MQ 查询 ClickHouse
func (h *ObserveHandler) TracesList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	clusterID, ok := requireClusterID(r)
	if !ok {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}

	// 绝对时间 / 自定义时间范围 → Command/MQ
	timeRange := r.URL.Query().Get("time_range")
	startTime := r.URL.Query().Get("start_time")
	endTime := r.URL.Query().Get("end_time")

	if startTime != "" && endTime != "" {
		params := traceListParams(r)
		params.TimeWindow = command.TimeWindow{StartTime: startTime, EndTime: endTime}
		h.writeTraceList(w, r, clusterID, params, 30*time.Second)
		return
	}

	if timeRange != "" && timeRange != "15m" {
		minutes, ok := parseTimeRangeMinutes(timeRange)
		if !ok {
			writeInvalidQuery(w, "invalid time_range")
			return
		}
		params := traceListParams(r)
		params.TimeWindow = command.TimeWindow{Since: fmt.Sprintf("%dm", minutes)}
		h.writeTraceList(w, r, clusterID, params, cacheTTLForMinutes(minutes))
		return
	}

	otel, err := h.querySvc.GetOTelSnapshot(r.Context(), clusterID)
	if err != nil || otel == nil {
		writeSnapshotMissing(w, err)
		return
	}

	// 按命名空间或环境筛：快照里的最近链路只带服务名，分不开两个命名空间（或两个环境）里同名的服务。
	// 快照这段时间里同名的服务只有所选的那一个时照旧用快照；还有别的时按快照同一个时间窗经 Agent 查
	if params := traceListParams(r); params.Service != "" && sharesServiceName(otel.APMServices, params.Service, params.Scope()) {
		params.TimeWindow = command.TimeWindow{Since: fmt.Sprintf("%dm", int(apm.SnapshotWindow.Minutes()))}
		h.writeTraceList(w, r, clusterID, params, 30*time.Second)
		return
	}

	// 快照到了、只是最近没有链路：是「没有」，不是「没取到」
	traces := otel.RecentTraces
	if traces == nil {
		traces = []apm.TraceSummary{}
	}

	// 客户端过滤
	if svc := r.URL.Query().Get("service"); svc != "" {
		filtered := traces[:0:0]
		for _, t := range traces {
			if sliceContains(t.Services, svc) {
				filtered = append(filtered, t)
			}
		}
		traces = filtered
	}
	// 快照路径不按 operation 过滤：RootOperation 是入口服务的操作名，
	// 子服务 operation 与之不同会被误过滤。Service 过滤已缩小范围足够。
	if v := r.URL.Query().Get("min_duration"); v != "" {
		if minMs, err := strconv.ParseFloat(v, 64); err == nil {
			filtered := traces[:0:0]
			for _, t := range traces {
				if t.DurationMs >= minMs {
					filtered = append(filtered, t)
				}
			}
			traces = filtered
		}
	}

	switch r.URL.Query().Get("sort") {
	case "":
	case command.TraceSortDurationDesc:
		sorted := append(traces[:0:0], traces...)
		sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].DurationMs > sorted[j].DurationMs })
		traces = sorted
	default:
		writeInvalidQuery(w, "invalid sort")
		return
	}

	// 分页
	total := len(traces)
	offset := 0
	limit := total
	if v := r.URL.Query().Get("offset"); v != "" {
		if i, err := strconv.Atoi(v); err == nil && i > 0 {
			offset = i
		}
	}
	if v := r.URL.Query().Get("limit"); v != "" {
		if i, err := strconv.Atoi(v); err == nil && i > 0 {
			limit = i
		}
	}
	if offset >= total {
		traces = traces[:0]
	} else {
		end := offset + limit
		if end > total {
			end = total
		}
		traces = traces[offset:end]
	}

	handler.WriteJSON(w, http.StatusOK, traceListResponse{Message: "获取成功", Data: traceList{Traces: traces, Total: total}})
}

// writeTraceList 经指令通道查链路列表（Agent 给数组），包成与快照直读相同的 {traces, total}
func (h *ObserveHandler) writeTraceList(w http.ResponseWriter, r *http.Request, clusterID string, params command.QueryTracesParams, ttl time.Duration) {
	raw, err := h.queries.run(r.Context(), clusterID, command.ActionQueryTraces, params, ttl)
	if err != nil {
		writeQueryError(w, err)
		return
	}
	var traces []apm.TraceSummary
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &traces); err != nil {
			handler.WriteInternalError(w, "Station 返回的链路列表无法解析", err)
			return
		}
	}
	if traces == nil {
		traces = []apm.TraceSummary{}
	}
	handler.WriteJSON(w, http.StatusOK, traceListResponse{Message: "获取成功", Data: traceList{Traces: traces, Total: len(traces)}})
}

// TracesDetail GET /api/v2/observe/traces/{id}
func (h *ObserveHandler) TracesDetail(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := requireClusterID(r)
	if !ok {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}

	traceID := r.PathValue("id")
	if traceID == "" {
		writeInvalidQuery(w, "trace_id is required")
		return
	}

	d, err := h.TraceDetail(r.Context(), clusterID, traceID)
	if err != nil {
		var parseErr *traceParseError
		if errors.As(err, &parseErr) {
			handler.WriteInternalError(w, "Station 返回的链路详情无法解析", err)
			return
		}
		writeQueryError(w, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, traceDetailResponse{Message: "获取成功", Data: traceDetailView{TraceDetail: d, HasError: d.FirstErrorSpan() != nil, FocusSpanID: d.FocusSpanID(), Flow: tracesteps.Of(d)}})
}

// traceParseError Agent 给的链路详情解析不了（与查询失败分开报）
type traceParseError struct{ err error }

func (e *traceParseError) Error() string { return e.err.Error() }
func (e *traceParseError) Unwrap() error { return e.err }

// TracesCorrelations GET /api/v2/observe/traces/correlations
//
// 相关性分析（对齐 Elastic APM Correlations）：慢/错的入口 span 相比
// 全量，哪些属性值显著超标。mode = latency | failure（默认 failure）。
func (h *ObserveHandler) TracesCorrelations(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	clusterID, ok := requireClusterID(r)
	if !ok {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}

	q := r.URL.Query()
	params := command.QueryTracesParams{
		SubAction:  command.TraceCorrelations,
		Service:    q.Get("service"),
		Namespace:  q.Get("namespace"),
		Operation:  q.Get("operation"),
		Mode:       q.Get("mode"),
		EnvGroup:   q.Get("env_group"),
		TimeWindow: command.TimeWindow{StartTime: q.Get("start_time"), EndTime: q.Get("end_time")},
	}
	if q.Has("env") { // 带了（含空值 = 未标环境）才按环境筛；长度由指令的 Validate 核对
		env := q.Get("env")
		params.Env = &env
	}
	// 与其他观测接口同一个时间窗上限
	if tr := q.Get("time_range"); tr != "" {
		minutes, ok := parseTimeRangeMinutes(tr)
		if !ok {
			writeInvalidQuery(w, "invalid time_range")
			return
		}
		params.Since = fmt.Sprintf("%dm", minutes)
	}
	// 统计结果短缓存：相关性分析是重查询，同参数 30 秒内不重算
	h.executeQuery(w, r, clusterID, command.ActionQueryTraces, params, 30*time.Second)
}

// traceListParams 指令通道的链路列表参数：sort 取值由指令的 Validate 按允许名单核对（不认识的 400）；
// limit 不给时取 500（原来的默认），给了按给的（超过指令的上限同样 400）；min_duration 解析不了时不过滤
func traceListParams(r *http.Request) command.QueryTracesParams {
	q := r.URL.Query()
	p := command.QueryTracesParams{
		SubAction:  command.TraceListTraces,
		Limit:      500,
		Service:    q.Get("service"),
		Namespace:  q.Get("namespace"),
		Operation:  q.Get("operation"),
		StatusCode: q.Get("status_code"),
		Method:     q.Get("method"),
		Sort:       q.Get("sort"),
		EnvGroup:   q.Get("env_group"),
	}
	if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 {
		p.Limit = v
	}
	if q.Has("env") { // 带了（含空值 = 未标环境）才按环境筛；长度由指令的 Validate 核对
		env := q.Get("env")
		p.Env = &env
	}
	if v, err := strconv.ParseFloat(q.Get("min_duration"), 64); err == nil && v > 0 {
		p.MinDurationMs = v
	}
	return p
}

// traceDetailTTL 链路详情的缓存期（详情页与它的结论句共用同一份）
const traceDetailTTL = 30 * time.Second

// TraceDetail 一条链路的详情（insight.TraceSource）：与 GET /api/v2/observe/traces/{id} 同一个查询、同一份缓存，
// 详情页随后来要结论句时不再给 Agent 多发一条指令
func (h *ObserveHandler) TraceDetail(ctx context.Context, clusterID, traceID string) (*apm.TraceDetail, error) {
	raw, err := h.queries.run(ctx, clusterID, command.ActionQueryTraceDetail, command.QueryTraceDetailParams{TraceID: traceID}, traceDetailTTL)
	if err != nil {
		return nil, err
	}
	var d apm.TraceDetail
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, &traceParseError{fmt.Errorf("解析链路 %s: %w", traceID, err)}
	}
	d.DropGenAIEventContent() // 旧版 Agent 不去，这里兜底
	return &d, nil
}
