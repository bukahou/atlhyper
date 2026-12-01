package handler

import (
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/insight"
)

// insightDefaultWindow 结论看的时间窗（不给 from / to 时）
const insightDefaultWindow = time.Hour

// InsightHandler GET /api/v2/insights/{scope}：每个 scope 单独登记路由，权限与那一页的主体数据相同
type InsightHandler struct {
	builder insight.Builder
	now     func() time.Time
}

// NewInsightHandler 创建结论 Handler
func NewInsightHandler(builder insight.Builder) *InsightHandler {
	return &InsightHandler{builder: builder, now: time.Now}
}

// ForScope 某个 scope 的处理函数
func (h *InsightHandler) ForScope(scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		clusterID := ClusterIDFromQuery(r)
		if clusterID == "" {
			WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
			return
		}
		from, to, err := ParseTimeWindow(r, insightDefaultWindow, h.now())
		if err != nil {
			WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
			return
		}
		out, err := h.builder.Build(r.Context(), insight.Request{
			Scope: scope, ClusterID: clusterID, Key: r.URL.Query().Get("key"), From: from, To: to,
			Window: r.URL.Query().Get("window"),
		})
		switch {
		case errors.Is(err, insight.ErrInvalidParams):
			WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
		case errors.Is(err, insight.ErrNotReady), errors.Is(err, insight.ErrNotFound), errors.Is(err, insight.ErrUnknownScope):
			WriteViewError(w, http.StatusNotFound, CodeNotFound, err.Error())
		case err != nil:
			writeError(w, http.StatusInternalServerError, "生成结论失败")
		default:
			writeJSON(w, http.StatusOK, out)
		}
	}
}
