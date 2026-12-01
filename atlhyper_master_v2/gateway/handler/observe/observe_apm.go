// atlhyper_master_v2/gateway/handler/observe_apm.go
// APM 信号域 Handler 方法（Traces / Services / Stats / TimeSeries）
package observe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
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
		h.executeQuery(w, r, clusterID, command.ActionQueryTraces, params, 30*time.Second)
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
		h.executeQuery(w, r, clusterID, command.ActionQueryTraces, params, cacheTTLForMinutes(minutes))
		return
	}

	otel, err := h.querySvc.GetOTelSnapshot(r.Context(), clusterID)
	if err != nil || otel == nil || len(otel.RecentTraces) == 0 {
		handler.WriteError(w, http.StatusNotFound, "数据尚未就绪")
		return
	}

	traces := otel.RecentTraces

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
		traces = nil
	} else {
		end := offset + limit
		if end > total {
			end = total
		}
		traces = traces[offset:end]
	}

	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "获取成功",
		"data": map[string]interface{}{
			"traces": traces,
			"total":  total,
		},
	})
}

// TracesServices GET /api/v2/observe/traces/services (Dashboard: 快照直读 / 自定义时间: Command)
func (h *ObserveHandler) TracesServices(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	clusterID, ok := requireClusterID(r)
	if !ok {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}

	timeRange := r.URL.Query().Get("time_range")
	startTime := r.URL.Query().Get("start_time")
	endTime := r.URL.Query().Get("end_time")

	if startTime != "" && endTime != "" {
		params := command.QueryTracesParams{SubAction: command.TraceListServices, TimeWindow: command.TimeWindow{StartTime: startTime, EndTime: endTime}}
		h.executeQuery(w, r, clusterID, command.ActionQueryTraces, params, 30*time.Second)
		return
	}

	if timeRange != "" && timeRange != "15m" {
		minutes, ok := parseTimeRangeMinutes(timeRange)
		if !ok {
			writeInvalidQuery(w, "invalid time_range")
			return
		}
		params := command.QueryTracesParams{SubAction: command.TraceListServices, TimeWindow: command.TimeWindow{Since: fmt.Sprintf("%dm", minutes)}}
		h.executeQuery(w, r, clusterID, command.ActionQueryTraces, params, cacheTTLForMinutes(minutes))
		return
	}

	otel, err := h.querySvc.GetOTelSnapshot(r.Context(), clusterID)
	if err != nil || otel == nil || otel.APMServices == nil {
		handler.WriteError(w, http.StatusNotFound, "数据尚未就绪")
		return
	}
	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "获取成功",
		"data":    otel.APMServices,
	})
}

// TracesTopology GET /api/v2/observe/traces/topology (Dashboard: 快照直读 / 自定义时间: Command)
func (h *ObserveHandler) TracesTopology(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	clusterID, ok := requireClusterID(r)
	if !ok {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}

	timeRange := r.URL.Query().Get("time_range")
	startTime := r.URL.Query().Get("start_time")
	endTime := r.URL.Query().Get("end_time")

	if startTime != "" && endTime != "" {
		params := command.QueryTracesParams{SubAction: command.TraceTopology, TimeWindow: command.TimeWindow{StartTime: startTime, EndTime: endTime}}
		h.executeQuery(w, r, clusterID, command.ActionQueryTraces, params, 30*time.Second)
		return
	}

	if timeRange != "" && timeRange != "15m" {
		minutes, ok := parseTimeRangeMinutes(timeRange)
		if !ok {
			writeInvalidQuery(w, "invalid time_range")
			return
		}
		params := command.QueryTracesParams{SubAction: command.TraceTopology, TimeWindow: command.TimeWindow{Since: fmt.Sprintf("%dm", minutes)}}
		h.executeQuery(w, r, clusterID, command.ActionQueryTraces, params, cacheTTLForMinutes(minutes))
		return
	}

	otel, err := h.querySvc.GetOTelSnapshot(r.Context(), clusterID)
	if err != nil || otel == nil || otel.APMTopology == nil {
		handler.WriteError(w, http.StatusNotFound, "数据尚未就绪")
		return
	}
	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "获取成功",
		"data":    otel.APMTopology,
	})
}

// TracesOperations GET /api/v2/observe/traces/operations (Dashboard: 快照直读 / 自定义时间: Command)
// 返回操作级聚合统计，支持 ?service=xxx 过滤
func (h *ObserveHandler) TracesOperations(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	clusterID, ok := requireClusterID(r)
	if !ok {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}

	timeRange := r.URL.Query().Get("time_range")
	startTime := r.URL.Query().Get("start_time")
	endTime := r.URL.Query().Get("end_time")

	if startTime != "" && endTime != "" {
		params := command.QueryTracesParams{SubAction: command.TraceListOperations, TimeWindow: command.TimeWindow{StartTime: startTime, EndTime: endTime}}
		h.executeQuery(w, r, clusterID, command.ActionQueryTraces, params, 30*time.Second)
		return
	}

	if timeRange != "" && timeRange != "15m" {
		minutes, ok := parseTimeRangeMinutes(timeRange)
		if !ok {
			writeInvalidQuery(w, "invalid time_range")
			return
		}
		params := command.QueryTracesParams{SubAction: command.TraceListOperations, TimeWindow: command.TimeWindow{Since: fmt.Sprintf("%dm", minutes)}}
		h.executeQuery(w, r, clusterID, command.ActionQueryTraces, params, cacheTTLForMinutes(minutes))
		return
	}

	otel, err := h.querySvc.GetOTelSnapshot(r.Context(), clusterID)
	if err != nil || otel == nil || otel.APMOperations == nil {
		handler.WriteError(w, http.StatusNotFound, "数据尚未就绪")
		return
	}

	ops := otel.APMOperations

	// 按 service 过滤
	if svc := r.URL.Query().Get("service"); svc != "" {
		filtered := ops[:0:0]
		for _, o := range ops {
			if o.ServiceName == svc {
				filtered = append(filtered, o)
			}
		}
		ops = filtered
	}

	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "获取成功",
		"data":    ops,
	})
}

// TracesDetail GET /api/v2/observe/traces/{id}
func (h *ObserveHandler) TracesDetail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	clusterID, ok := requireClusterID(r)
	if !ok {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}

	// 解析 trace ID
	traceID := strings.TrimPrefix(r.URL.Path, "/api/v2/observe/traces/")
	traceID = strings.TrimSuffix(traceID, "/")
	if traceID == "" {
		writeInvalidQuery(w, "trace_id is required")
		return
	}

	h.executeQuery(w, r, clusterID, command.ActionQueryTraceDetail, command.QueryTraceDetailParams{TraceID: traceID}, traceDetailTTL)
}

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
		Operation:  q.Get("operation"),
		Mode:       q.Get("mode"),
		TimeWindow: command.TimeWindow{StartTime: q.Get("start_time"), EndTime: q.Get("end_time")},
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

// TracesStats GET /api/v2/observe/traces/stats
// 通过 Command/MQ 查询 HTTP 状态码分布和数据库操作统计
func (h *ObserveHandler) TracesStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	clusterID, ok := requireClusterID(r)
	if !ok {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}

	subAction := r.URL.Query().Get("sub_action")
	if subAction != command.TraceHTTPStats && subAction != command.TraceDBStats {
		writeInvalidQuery(w, "sub_action 须为 http_stats 或 db_stats")
		return
	}
	service := r.URL.Query().Get("service")
	if service == "" {
		writeInvalidQuery(w, "service is required")
		return
	}

	startTime := r.URL.Query().Get("start_time")
	endTime := r.URL.Query().Get("end_time")

	if startTime != "" && endTime != "" {
		params := command.QueryTracesParams{SubAction: subAction, Service: service, TimeWindow: command.TimeWindow{StartTime: startTime, EndTime: endTime}}
		h.executeQuery(w, r, clusterID, command.ActionQueryTraces, params, 30*time.Second)
		return
	}

	minutes := 15
	if tr := r.URL.Query().Get("time_range"); tr != "" {
		if m, valid := parseTimeRangeMinutes(tr); valid {
			minutes = m
		}
	}

	params := command.QueryTracesParams{SubAction: subAction, Service: service, TimeWindow: command.TimeWindow{Since: fmt.Sprintf("%dm", minutes)}}

	h.executeQuery(w, r, clusterID, command.ActionQueryTraces, params, cacheTTLForMinutes(minutes))
}

// APMServiceSeries GET /api/v2/observe/traces/services/{name}/series
// ≤60min: 从 Concentrator 预聚合读取；>60min: Command/MQ 查询 ClickHouse
func (h *ObserveHandler) APMServiceSeries(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	clusterID, ok := requireClusterID(r)
	if !ok {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}

	// 解析路径: /api/v2/observe/traces/services/{name}/series
	path := strings.TrimPrefix(r.URL.Path, "/api/v2/observe/traces/services/")
	path = strings.TrimSuffix(path, "/series")
	path = strings.TrimSuffix(path, "/")
	serviceName := path
	if serviceName == "" {
		writeInvalidQuery(w, "service name is required")
		return
	}

	minutes := windowMinutesParam(r, "minutes", 60)

	// >60min: 走 Command/MQ 查询 ClickHouse（Concentrator 只存 60 分钟）
	if minutes > 60 {
		params := command.QueryTracesParams{SubAction: command.TraceServiceSeries, Service: serviceName, TimeWindow: command.TimeWindow{Since: fmt.Sprintf("%dm", minutes)}}
		h.executeQuery(w, r, clusterID, command.ActionQueryTraces, params, cacheTTLForMinutes(minutes))
		return
	}

	// ≤60min: 优先从 Concentrator 预聚合读取，无数据时回退 ClickHouse
	otel, err := h.querySvc.GetOTelSnapshot(r.Context(), clusterID)
	if err == nil && otel != nil && otel.APMTimeSeries != nil {
		for _, s := range otel.APMTimeSeries {
			if s.ServiceName == serviceName {
				points := filterAPMPointsByMinutes(s.Points, minutes)
				if len(points) > 0 {
					handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
						"message": "获取成功",
						"data": map[string]interface{}{
							"service":   serviceName,
							"namespace": s.Namespace,
							"points":    points,
						},
					})
					return
				}
			}
		}
	}

	// Concentrator 无数据（如最近无流量），回退到 ClickHouse 查询
	params := command.QueryTracesParams{SubAction: command.TraceServiceSeries, Service: serviceName, TimeWindow: command.TimeWindow{Since: fmt.Sprintf("%dm", minutes)}}
	h.executeQuery(w, r, clusterID, command.ActionQueryTraces, params, cacheTTLForMinutes(minutes))
}

// traceListParams 链路列表的筛选条件（时间范围由调用方补）
// traceListParams 指令通道的链路列表参数：sort 取值由指令的 Validate 按允许名单核对（不认识的 400）；
// limit 不给时取 500（原来的默认），给了按给的（超过指令的上限同样 400）；min_duration 解析不了时不过滤
func traceListParams(r *http.Request) command.QueryTracesParams {
	q := r.URL.Query()
	p := command.QueryTracesParams{
		SubAction:  command.TraceListTraces,
		Limit:      500,
		Service:    q.Get("service"),
		Operation:  q.Get("operation"),
		StatusCode: q.Get("status_code"),
		Method:     q.Get("method"),
		Sort:       q.Get("sort"),
	}
	if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 {
		p.Limit = v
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
		return nil, fmt.Errorf("解析链路 %s: %w", traceID, err)
	}
	return &d, nil
}
