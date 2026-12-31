package observe

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/service"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/middleware"
)

// MiddlewareHistoryHandler 一套数据库、缓存的曲线
type MiddlewareHistoryHandler struct {
	svc     service.QueryMiddleware
	queries *commandQuery
}

// NewMiddlewareHistoryHandler 创建 MiddlewareHistoryHandler
func NewMiddlewareHistoryHandler(svc service.QueryMiddleware, ops ObserveOps) *MiddlewareHistoryHandler {
	return &MiddlewareHistoryHandler{svc: svc, queries: newCommandQuery(ops)}
}

// Get GET /api/v2/observe/middleware/history：id 是清单里的编号，hours 回看几小时（默认 24）
func (h *MiddlewareHistoryHandler) Get(w http.ResponseWriter, r *http.Request) {
	clusterID, id := r.URL.Query().Get("cluster_id"), r.URL.Query().Get("id")
	if clusterID == "" || id == "" {
		writeInvalidQuery(w, "缺少 cluster_id 或 id")
		return
	}
	list, err := h.svc.ListMiddleware(r.Context(), clusterID)
	switch {
	case errors.Is(err, model.ErrSnapshotNotReady):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNoSnapshot, "集群还没有上报数据")
		return
	case err != nil:
		handler.WriteViewError(w, http.StatusInternalServerError, handler.CodeInternal, "读中间件的清单失败")
		return
	}
	at := slices.IndexFunc(list.Systems, func(s model.MiddlewareSystem) bool { return s.ID == id })
	if at < 0 {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "没有这一套")
		return
	}
	system := &list.Systems[at]
	minutes := windowHoursParamMinutes(r, "hours", 24)
	end := time.Now().UTC()
	out := model.MiddlewareHistory{ID: id, Start: end.Add(-time.Duration(minutes) * time.Minute).Format(time.RFC3339), End: end.Format(time.RFC3339), Curves: []model.MiddlewareCurve{}}
	if len(system.Instances) > 0 { // 只从链路里看到的没有自己的数，不去问
		params := command.QueryMetricsParams{SubAction: command.MetricsMiddlewareHistory, Namespace: system.Namespace, Since: (time.Duration(minutes) * time.Minute).String()}
		for _, i := range system.Instances {
			if !slices.Contains(params.Pods, i.Pod) {
				params.Pods = append(params.Pods, i.Pod)
			}
		}
		raw, err := h.queries.run(r.Context(), clusterID, command.ActionQueryMetrics, params, cacheTTLForMinutes(minutes))
		if err != nil {
			writeQueryError(w, err)
			return
		}
		var curves []middleware.Curve
		if err := json.Unmarshal(raw, &curves); err != nil {
			handler.WriteViewError(w, http.StatusBadGateway, handler.CodeUpstreamUnavailable, "Station 返回的曲线无法解析")
			return
		}
		out.Curves = model.MiddlewareCurvesOf(system.Instances, curves)
	}
	handler.WriteJSON(w, http.StatusOK, out)
}
