package observe

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/shared/model"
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
	span, ok := requestedSpan(w, r, 24)
	if !ok {
		return
	}
	out := model.MiddlewareHistory{ID: id, Start: span.start.UTC().Format(time.RFC3339), End: span.end.UTC().Format(time.RFC3339), Curves: []model.MiddlewareCurve{}}
	if len(system.Instances) > 0 { // 只从链路里看到的没有自己的数，不去问
		raw, err := h.queries.run(r.Context(), clusterID, command.ActionQueryMetrics, system.HistoryParams(span.window()), cacheTTLForMinutes(span.minutes()))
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
		for i := range out.Curves { // 旧的 Station 不认得起止，给的是到现在为止的
			points := map[string][]model.TimeSeriesPoint{"": out.Curves[i].Points}
			span.within(points)
			out.Curves[i].Points = points[""]
		}
	}
	handler.WriteJSON(w, http.StatusOK, out)
}
