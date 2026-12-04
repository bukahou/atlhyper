// atlhyper_master_v2/gateway/handler/observe_logs.go
// Logs 信号域 Handler 方法
package observe

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

// logsQueryBody 日志查询的请求体
type logsQueryBody struct {
	ClusterID string `json:"cluster_id"`
	Query     string `json:"query,omitempty"`
	Service   string `json:"service,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Level     string `json:"level,omitempty"`
	Scope     string `json:"scope,omitempty"`
	TraceID   string `json:"trace_id,omitempty"`
	SpanID    string `json:"span_id,omitempty"`
	Limit     int    `json:"limit,omitempty"`
	Offset    int    `json:"offset,omitempty"`
	Since     string `json:"since,omitempty"`
	StartTime string `json:"start_time,omitempty"`
	EndTime   string `json:"end_time,omitempty"`
}

// params 转成下发给 Agent 的日志列表查询
func (b logsQueryBody) params() command.QueryLogsParams {
	return command.QueryLogsParams{
		SubAction:  command.LogsList,
		TimeWindow: command.TimeWindow{Since: b.Since, StartTime: b.StartTime, EndTime: b.EndTime},
		Query:      b.Query,
		Service:    b.Service,
		Namespace:  b.Namespace,
		Level:      b.Level,
		Scope:      b.Scope,
		TraceID:    b.TraceID,
		SpanID:     b.SpanID,
		Limit:      b.Limit,
		Offset:     b.Offset,
	}
}

// LogsQuery POST /api/v2/observe/logs/query
//
// 所有日志查询统一走 Command → Agent → ClickHouse（Kibana 模式）
// 日志不缓存在 Master 内存中，按需实时查询
func (h *ObserveHandler) LogsQuery(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	// 请求体只认这些字段：⛔ 不把浏览器给的任意键（含子动作）带给 Agent
	var body logsQueryBody
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeInvalidQuery(w, "invalid JSON body")
		return
	}
	if body.ClusterID == "" {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}
	h.executeQuery(w, r, body.ClusterID, command.ActionQueryLogs, body.params(), 0)
}

// LogsHistogram GET /api/v2/observe/logs/histogram
//
// 直方图始终走 ClickHouse 聚合查询，返回 ~30 个预聚合桶
func (h *ObserveHandler) LogsHistogram(w http.ResponseWriter, r *http.Request) {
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
	// 柱图本身 0 级可看；按关键词数等于在读正文（能逐个试出正文里有没有某个词），要 logs.read
	if q.Get("query") != "" && !middleware.Allowed(middleware.GetPrincipal(r.Context()).Level, middleware.PermLogsRead) {
		handler.WriteViewError(w, http.StatusForbidden, handler.CodeForbiddenField, "按关键词统计要有查看日志正文的权限")
		return
	}
	params, minutes, msg := histogramWindow(q.Get("since"), q.Get("start_time"), q.Get("end_time"))
	if msg != "" {
		writeInvalidQuery(w, msg)
		return
	}
	params.SubAction = command.LogsHistogram
	params.Service, params.Namespace, params.Level = q.Get("service"), q.Get("namespace"), q.Get("level")
	params.Scope, params.Query = q.Get("scope"), q.Get("query")

	h.executeQuery(w, r, clusterID, command.ActionQueryLogs, params, cacheTTLForMinutes(minutes))
}

// histogramWindow 柱图（与日志页那句结论）的时间窗：since 换成分钟数（超过上限按上限），给了起止时刻时照用；
// minutes 是窗口长度（定缓存期），默认 15 分钟
func histogramWindow(since, start, end string) (command.QueryLogsParams, int, string) {
	params := command.QueryLogsParams{TimeWindow: command.TimeWindow{StartTime: start, EndTime: end}}
	minutes := 15
	if since != "" {
		m, ok := parseTimeRangeMinutes(since)
		if !ok {
			return params, 0, "since 格式不合法（如 15m、1h、24h）"
		}
		params.Since = fmt.Sprintf("%dm", m)
		minutes = m
	} else if start != "" {
		// 绝对时间：按跨度定缓存期
		if startT, err := time.Parse(time.RFC3339Nano, start); err == nil {
			if endT, err := time.Parse(time.RFC3339Nano, end); err == nil {
				minutes = int(endT.Sub(startT).Minutes())
			}
		}
	}
	return params, minutes, ""
}

type logsSummaryResponse struct {
	Message string            `json:"message"`
	Data    *logmodel.Summary `json:"data"`
}

// LogsSummary GET /api/v2/observe/logs/summary (Dashboard: 快照直读)
func (h *ObserveHandler) LogsSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	clusterID, ok := requireClusterID(r)
	if !ok {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}

	otel, err := h.querySvc.GetOTelSnapshot(r.Context(), clusterID)
	if err != nil || otel == nil || otel.LogsSummary == nil {
		writeSnapshotMissing(w, err)
		return
	}
	out := *otel.LogsSummary // 快照共用，不改原件
	if out.LatestAt != nil && out.LatestAt.Unix() <= 0 {
		out.LatestAt = nil // 旧版 Agent 在没有日志时给纪元起点
	}
	handler.WriteJSON(w, http.StatusOK, logsSummaryResponse{Message: "获取成功", Data: &out})
}
