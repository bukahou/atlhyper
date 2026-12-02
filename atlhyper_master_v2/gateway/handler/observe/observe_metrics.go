// atlhyper_master_v2/gateway/handler/observe_metrics.go
// Metrics 信号域 Handler 方法
package observe

import (
	"AtlHyper/model_v3/metrics"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model"
)

// MetricsSummary GET /api/v2/observe/metrics/summary (Dashboard: 快照直读)
func (h *ObserveHandler) MetricsSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	clusterID, ok := requireClusterID(r)
	if !ok {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}

	summary, err := h.querySvc.GetInfraSummary(r.Context(), clusterID)
	switch {
	case errors.Is(err, model.ErrSnapshotNotReady):
		writeSnapshotMissing(w, nil)
		return
	case err != nil:
		handler.WriteError(w, http.StatusInternalServerError, "读取节点指标概要失败")
		return
	}
	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "获取成功",
		"data":    summary,
	})
}

// MetricsNodes GET /api/v2/observe/metrics/nodes (Dashboard: 快照直读)
func (h *ObserveHandler) MetricsNodes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	clusterID, ok := requireClusterID(r)
	if !ok {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}

	views, err := h.querySvc.ListNodeMetricsViews(r.Context(), clusterID)
	switch {
	case errors.Is(err, model.ErrSnapshotNotReady):
		writeSnapshotMissing(w, nil)
		return
	case err != nil:
		handler.WriteError(w, http.StatusInternalServerError, "读取节点指标失败")
		return
	}
	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "获取成功",
		"data":    views,
	})
}

// MetricsHardware GET /api/v2/observe/metrics/hardware
//
// 硬件健康矩阵：每格自带 status，缺传感器的格子为 null（前端显示「无数据」）
func (h *ObserveHandler) MetricsHardware(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	clusterID, ok := requireClusterID(r)
	if !ok {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}

	health, err := h.querySvc.GetHardwareHealth(r.Context(), clusterID)
	if err != nil || health == nil {
		writeSnapshotMissing(w, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "获取成功",
		"data":    health,
	})
}

// MetricsNodeSeries GET /api/v2/observe/metrics/nodes/{name}/series：一个节点一项指标的时序（预聚合时序优先，≤15 分钟降级到 OTel 环形缓冲）
func (h *ObserveHandler) MetricsNodeSeries(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := requireClusterID(r)
	if !ok {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}
	nodeName := r.PathValue("name")
	otel, err := h.querySvc.GetOTelSnapshot(r.Context(), clusterID)
	if err != nil || otel == nil {
		writeSnapshotMissing(w, err)
		return
	}
	metric := r.URL.Query().Get("metric")
	minutes := windowMinutesParam(r, "minutes", 30)
	points, _, err := resolveNodeSeries(h.querySvc, r.Context(), clusterID, nodeName, metric, minutes)
	if err != nil {
		handler.WriteInternalError(w, "读取节点时序失败", err)
		return
	}
	if len(points) == 0 {
		// 超过预聚合范围要经 Agent 查 ClickHouse，还没做：照实说没有
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNoSnapshot, "时序数据未就绪")
		return
	}
	handler.WriteJSON(w, http.StatusOK, nodeSeriesResponse{Message: "获取成功", Data: nodeSeries{Metric: metric, Points: points}})
}

// nodeSeries 一个节点一项指标的时序
type nodeSeries struct {
	Metric string          `json:"metric"`
	Points []metrics.Point `json:"points"`
}

type nodeSeriesResponse struct {
	Message string     `json:"message"`
	Data    nodeSeries `json:"data"`
}

// MetricsNodeDetail GET /api/v2/observe/metrics/nodes/{name}：节点表那一行 + 硬件与系统
func (h *ObserveHandler) MetricsNodeDetail(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := requireClusterID(r)
	if !ok {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}
	detail, err := h.querySvc.GetNodeDetail(r.Context(), clusterID, r.PathValue("name"))
	switch {
	case errors.Is(err, model.ErrSnapshotNotReady):
		writeSnapshotMissing(w, nil)
	case err != nil:
		handler.WriteError(w, http.StatusInternalServerError, "读取节点失败")
	case detail == nil:
		handler.WriteError(w, http.StatusNotFound, "节点未找到")
	default:
		handler.WriteJSON(w, http.StatusOK, map[string]interface{}{"message": "获取成功", "data": detail})
	}
}
