// atlhyper_master_v2/gateway/handler/observe_metrics.go
// Metrics 信号域 Handler 方法
package observe

import (
	"errors"
	"net/http"
	"time"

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
		"window":  model.WindowAt(time.Now()), // 现在的读数（最新的快照）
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
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "节点未找到")
	default:
		handler.WriteJSON(w, http.StatusOK, map[string]interface{}{"message": "获取成功", "data": detail})
	}
}
