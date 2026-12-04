package observe

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// TracesOverview GET /api/v2/observe/traces/overview：链路页顶上的四个数（某个服务的请求数、出错占比、P95、最慢的一段）。
// 默认的 15 分钟读快照；其余时间窗经指令通道让 Agent 查（服务统计与拓扑各一次，带缓存）。
// 指定的服务不在这个时间窗里时 404 not_found；没指定服务且一个服务都没有时 200、service 为空串
func (h *ObserveHandler) TracesOverview(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := requireClusterID(r)
	if !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "缺少 cluster_id")
		return
	}
	q := r.URL.Query()
	service := q.Get("service")
	window, ttl, msg := traceWindow(q.Get("time_range"), q.Get("start_time"), q.Get("end_time"))
	if msg != "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, msg)
		return
	}

	var services []apm.APMService
	var topo *apm.Topology
	if window == nil {
		otel, err := h.querySvc.GetOTelSnapshot(r.Context(), clusterID)
		if err != nil {
			handler.WriteError(w, http.StatusInternalServerError, "读取快照失败")
			return
		}
		if otel != nil {
			services, topo = otel.APMServices, otel.APMTopology
		}
	} else {
		raw, err := h.queries.run(r.Context(), clusterID, command.ActionQueryTraces, command.QueryTracesParams{SubAction: command.TraceListServices, TimeWindow: *window}, ttl)
		if err != nil {
			writeQueryError(w, err)
			return
		}
		if err := json.Unmarshal(raw, &services); err != nil {
			handler.WriteViewError(w, http.StatusBadGateway, handler.CodeUpstreamUnavailable, "Agent 返回的服务统计解析不了")
			return
		}
		// 拓扑取不到时四个数照给，只是没有「最慢的一段」；取不到要留痕
		raw, err = h.queries.run(r.Context(), clusterID, command.ActionQueryTraces, command.QueryTracesParams{SubAction: command.TraceTopology, TimeWindow: *window}, ttl)
		if err == nil {
			err = json.Unmarshal(raw, &topo)
		}
		if err != nil {
			topo = nil
			log.Warn("链路汇总取不到拓扑，最慢的一段留空", "cluster", clusterID, "err", err)
		}
	}
	out := convert.TraceOverview(services, topo, service)
	if out == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "这个时间窗里没有这个服务的链路")
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}

// traceWindow 时间参数 → 指令的时间窗；默认（不给或 15m）返回 nil，表示读快照
func traceWindow(timeRange, start, end string) (*command.TimeWindow, time.Duration, string) {
	if start != "" && end != "" {
		return &command.TimeWindow{StartTime: start, EndTime: end}, 30 * time.Second, ""
	}
	if timeRange == "" || timeRange == "15m" {
		return nil, 0, ""
	}
	minutes, ok := parseTimeRangeMinutes(timeRange)
	if !ok {
		return nil, 0, "time_range 写法不对"
	}
	return &command.TimeWindow{Since: fmt.Sprintf("%dm", minutes)}, cacheTTLForMinutes(minutes), ""
}
