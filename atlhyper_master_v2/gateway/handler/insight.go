package handler

import (
	"context"
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
)

// insightDefaultWindow 结论看的时间窗（不给 from / to 时）
const insightDefaultWindow = time.Hour

// InsightHandler GET /api/v2/insights/{scope}：每个 scope 单独登记路由，权限与那一页的主体数据相同
type InsightHandler struct {
	builder insight.Builder
	now     func() time.Time
	window  InsightWindowFetcher // 可选：日志与链路的结论跟顶栏的时间；nil 时一律用快照
}

// InsightWindowFetcher 日志页与链路页那句结论：页面给了时间窗时，按窗口从 Agent 现查（与页面上的柱图、服务统计同一套查询）
type InsightWindowFetcher interface {
	APMAt(ctx context.Context, clusterID string, from, to time.Time) (*model.APMWindow, error)
	LogsAt(ctx context.Context, clusterID string, from, to time.Time) (*model.LogsWindow, error)
}

// NewInsightHandler 创建结论 Handler；window 为 nil 时日志与链路的结论一律用快照
func NewInsightHandler(builder insight.Builder, window InsightWindowFetcher) *InsightHandler {
	return &InsightHandler{builder: builder, now: time.Now, window: window}
}

// insightSnapshotSpan 页面给的时间窗不超过这么长、且到现在为止时，快照就是这段时间的数据，不再现查
const insightSnapshotSpan = 16 * time.Minute

// windowed 页面明确给了时间窗（from / to 或 since）、且不是「最近 15 分钟」时为 true
func (h *InsightHandler) windowed(r *http.Request, from, to time.Time) bool {
	q := r.URL.Query()
	if q.Get("from") == "" && q.Get("to") == "" && q.Get("since") == "" {
		return false
	}
	return h.now().Sub(to) > time.Minute || to.Sub(from) > insightSnapshotSpan
}

// insightWindow 时间窗：页面给 since（顶栏的相对范围，如 6h、7d）时按它往前推，否则同 ParseTimeWindow
func (h *InsightHandler) insightWindow(r *http.Request) (time.Time, time.Time, error) {
	if s := r.URL.Query().Get("since"); s != "" && r.URL.Query().Get("from") == "" {
		d, err := command.ParseSince(s)
		if err != nil || d <= 0 || d > MaxTimeWindow {
			return time.Time{}, time.Time{}, errors.New("since 写法不对或超出上限")
		}
		to := h.now().UTC()
		return to.Add(-d), to, nil
	}
	return ParseTimeWindow(r, insightDefaultWindow, h.now())
}

// ForScope 某个 scope 的处理函数
func (h *InsightHandler) ForScope(scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		clusterID := ClusterIDFromQuery(r)
		if clusterID == "" {
			WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
			return
		}
		from, to, err := h.insightWindow(r)
		if err != nil {
			WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
			return
		}
		req := insight.Request{
			Scope: scope, ClusterID: clusterID, Key: r.URL.Query().Get("key"), From: from, To: to,
			Window: r.URL.Query().Get("window"),
		}
		if h.window != nil && (scope == insight.ScopeLogs || scope == insight.ScopeTraces) && h.windowed(r, from, to) {
			var werr error
			if scope == insight.ScopeLogs {
				req.Logs, werr = h.window.LogsAt(r.Context(), clusterID, from, to)
			} else {
				req.APM, werr = h.window.APMAt(r.Context(), clusterID, from, to)
			}
			if werr != nil {
				var we *WindowError
				if errors.As(werr, &we) {
					WriteJSON(w, we.Status, map[string]string{"error": we.Message, "code": we.Code})
				} else {
					WriteInternalError(w, "按时间窗查询失败", werr)
				}
				return
			}
		}
		out, err := h.builder.Build(r.Context(), req)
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
