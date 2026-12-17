package handler

import (
	"context"
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

// insightDefaultWindow 结论看的时间窗（不给 from / to 时）
const insightDefaultWindow = time.Hour

// InsightHandler GET /api/v2/insights/{scope}：每个 scope 单独登记路由，权限与那一页的主体数据相同
type InsightHandler struct {
	builder insight.Builder
	now     func() time.Time
	window  InsightWindowFetcher // 可选：日志、链路、服务三页的结论跟顶栏的时间；nil 时一律用快照
}

// InsightWindowFetcher 日志、链路、服务三页那句结论：页面给了时间窗时，按窗口从 Agent 现查
// （与页面上的柱图、服务统计同一套查询；窗口写法与页面相同，落到同一份缓存）
type InsightWindowFetcher interface {
	APMIn(ctx context.Context, clusterID string, w command.TimeWindow, detail bool) (*model.APMWindow, error)
	LogsIn(ctx context.Context, clusterID string, w command.TimeWindow) (*model.LogsWindow, error)
}

// NewInsightHandler 创建结论 Handler；window 为 nil 时日志、链路、服务三页的结论一律用快照
func NewInsightHandler(builder insight.Builder, window InsightWindowFetcher) *InsightHandler {
	return &InsightHandler{builder: builder, now: time.Now, window: window}
}

// insightRange 一次求结论的时间窗：起止时刻交给规则，agent 是现查时发给 Agent 的窗口
type insightRange struct {
	from, to time.Time
	agent    command.TimeWindow
	given    bool // 页面明确给了时间（from / to 或 since）
}

// insightWindow 时间窗：页面给 since（顶栏的相对范围，如 6h、7d）时按它往前推，发给 Agent 时照原样写 since（与页面的查询同一种写法）；
// 否则同 ParseTimeWindow，发给 Agent 时写起止时刻
func (h *InsightHandler) insightWindow(r *http.Request) (insightRange, error) {
	q := r.URL.Query()
	if s := q.Get("since"); s != "" && q.Get("from") == "" {
		d, err := command.ParseSince(s)
		if err != nil || d <= 0 || d > MaxTimeWindow {
			return insightRange{}, errors.New("since 写法不对或超出上限")
		}
		to := h.now().UTC()
		return insightRange{from: to.Add(-d), to: to, agent: command.TimeWindow{Since: s}, given: true}, nil
	}
	from, to, err := ParseTimeWindow(r, insightDefaultWindow, h.now())
	if err != nil {
		return insightRange{}, err
	}
	return insightRange{
		from: from, to: to, given: q.Get("from") != "" || q.Get("to") != "",
		agent: command.TimeWindow{StartTime: from.Format(time.RFC3339Nano), EndTime: to.Format(time.RFC3339Nano)},
	}, nil
}

// snapshotSpan 快照里这一页的数覆盖多长；0 = 这一页的结论不按窗口现查
func snapshotSpan(scope string) time.Duration {
	switch scope {
	case insight.ScopeLogs:
		return logmodel.SummaryWindow
	case insight.ScopeTraces, insight.ScopeServices, insight.ScopeMap, insight.ScopeService:
		return apm.SnapshotWindow
	}
	return 0
}

// windowed 页面给了时间窗、且快照不是这段时间的数（终点不在现在，或比快照覆盖的长）时为 true
func (h *InsightHandler) windowed(scope string, rng insightRange) bool {
	snap := snapshotSpan(scope)
	if h.window == nil || snap == 0 || !rng.given {
		return false
	}
	return h.now().Sub(rng.to) > time.Minute || rng.to.Sub(rng.from) > snap+time.Minute
}

// ForScope 某个 scope 的处理函数
func (h *InsightHandler) ForScope(scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		clusterID := ClusterIDFromQuery(r)
		if clusterID == "" {
			WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
			return
		}
		rng, err := h.insightWindow(r)
		if err != nil {
			WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
			return
		}
		env, ok := envParam(r)
		if !ok {
			WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "env 太长")
			return
		}
		ns, ok := namespaceParam(r)
		if !ok {
			WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "namespace 太长")
			return
		}
		req := insight.Request{
			Scope: scope, ClusterID: clusterID, Key: r.URL.Query().Get("key"), From: rng.from, To: rng.to,
			Window: r.URL.Query().Get("window"), Service: r.URL.Query().Get("service"), Namespace: ns, ErrorClass: r.URL.Query().Get("class"), Env: env,
		}
		if h.windowed(scope, rng) {
			var werr error
			if scope == insight.ScopeLogs {
				req.Logs, werr = h.window.LogsIn(r.Context(), clusterID, rng.agent)
			} else {
				req.APM, werr = h.window.APMIn(r.Context(), clusterID, rng.agent, scope == insight.ScopeService)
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
