package overview

import (
	"context"
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/insight"
	"AtlHyper/atlhyper_master/intake/apmwindow"
	"AtlHyper/atlhyper_master/self/telemetry"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model/apm"
	"AtlHyper/model/command"
)

// insightDefaultWindow 结论看的时间窗（不给 from / to 时）
const insightDefaultWindow = time.Hour

// InsightHandler GET /api/v2/insights/{scope}：每个 scope 单独登记路由，权限与那一页的主体数据相同
type InsightHandler struct {
	builder insight.Builder
	now     func() time.Time
	window  InsightWindowFetcher // 可选：服务三页（列表、详情、依赖图）的结论跟顶栏的时间；nil 时一律用快照
}

// InsightWindowFetcher 服务三页那句结论：页面给了时间窗时，按窗口从 Agent 现查
// （与页面上的服务统计同一套查询；窗口写法与页面相同，落到同一份缓存）
type InsightWindowFetcher interface {
	APMIn(ctx context.Context, clusterID string, w command.TimeWindow, parts apmwindow.Parts) (*model.APMWindow, error)
}

// NewInsightHandler 创建结论 Handler；window 为 nil 时服务三页的结论一律用快照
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
func (h *InsightHandler) insightWindow(r *http.Request, def time.Duration) (insightRange, error) {
	q := r.URL.Query()
	if s := q.Get("since"); s != "" && q.Get("from") == "" {
		d, err := command.ParseSince(s)
		if err != nil || d <= 0 || d > handler.MaxTimeWindow {
			return insightRange{}, errors.New("since 写法不对或超出上限")
		}
		to := h.now().UTC()
		return insightRange{from: to.Add(-d), to: to, agent: command.TimeWindow{Since: s}, given: true}, nil
	}
	from, to, err := handler.ParseTimeWindow(r, def, h.now())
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
	case phrases.ScopeServices, phrases.ScopeMap, phrases.ScopeService:
		return apm.SnapshotWindow
	}
	return 0
}

// windowed 页面给了时间窗、且快照不是这段时间的数（终点不在现在，或比快照覆盖的长）时为 true
func (h *InsightHandler) windowed(scope string, rng insightRange) bool {
	if h.window == nil || !rng.given {
		return false
	}
	snap := snapshotSpan(scope)
	if snap == 0 {
		return false
	}
	return h.now().Sub(rng.to) > time.Minute || rng.to.Sub(rng.from) > snap+time.Minute
}

// partsFor 这一页的结论除了服务统计还用到哪几样（与那一页本身要的相同，落到同一份结果）
func partsFor(scope string) apmwindow.Parts {
	return apmwindow.Parts{Topology: scope != phrases.ScopeServices, Operations: scope == phrases.ScopeService}
}

// ForScope 某个 scope 的处理函数
func (h *InsightHandler) ForScope(scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		clusterID, ok := handler.RequireClusterID(w, r)
		if !ok {
			return
		}
		rng, err := h.insightWindow(r, insightDefaultWindow)
		if err != nil {
			handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
			return
		}
		env, ok := handler.EnvParam(r)
		if !ok {
			handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "env 太长")
			return
		}
		group, ok := handler.EnvGroupParam(r)
		if !ok {
			handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, handler.EnvGroupInvalid)
			return
		}
		ns, ok := handler.NamespaceParam(r)
		if !ok {
			handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "namespace 太长")
			return
		}
		loc, ok := handler.ViewerZone(r)
		if !ok {
			handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "tz 要用 IANA 时区名，如 Asia/Tokyo")
			return
		}
		req := insight.Request{
			Scope: scope, ClusterID: clusterID, Key: r.URL.Query().Get("key"), From: rng.from, To: rng.to, Loc: loc,
			Service: r.URL.Query().Get("service"), Namespace: ns, ErrorClass: r.URL.Query().Get("class"), Env: env, EnvGroup: group,
		}
		if h.windowed(scope, rng) {
			var werr error
			req.APM, werr = h.window.APMIn(r.Context(), clusterID, rng.agent, partsFor(scope))
			if werr != nil {
				var we *handler.WindowError
				if errors.As(werr, &we) {
					handler.WriteJSON(w, we.Status, map[string]string{"error": we.Message, "code": we.Code})
				} else {
					handler.WriteInternalError(w, "按时间窗查询失败", werr)
				}
				return
			}
		}
		ctx, done := telemetry.Step(r.Context(), "assemble insights."+scope)
		out, err := h.builder.Build(ctx, req)
		done(handler.StepFailure(err, insight.ErrNotReady))
		switch {
		case errors.Is(err, insight.ErrInvalidParams):
			handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
		case errors.Is(err, insight.ErrNotReady), errors.Is(err, insight.ErrNotFound), errors.Is(err, insight.ErrUnknownScope):
			handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, err.Error())
		case err != nil:
			handler.WriteError(w, http.StatusInternalServerError, "生成结论失败")
		default:
			handler.WriteJSON(w, http.StatusOK, out)
		}
	}
}
