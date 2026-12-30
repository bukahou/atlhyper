package handler

import (
	"context"
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/apmwindow"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/telemetry"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

// insightDefaultWindow 结论看的时间窗（不给 from / to 时）；日志页的按 defaultWindowFor
const insightDefaultWindow = time.Hour

// defaultWindowFor 不给时间时这一页的结论看多久：日志页与柱图、列表同一个默认（logmodel.DefaultWindow），别的页 insightDefaultWindow
func defaultWindowFor(scope string) time.Duration {
	if scope == insight.ScopeLogs {
		return logmodel.DefaultWindow
	}
	return insightDefaultWindow
}

// InsightHandler GET /api/v2/insights/{scope}：每个 scope 单独登记路由，权限与那一页的主体数据相同
type InsightHandler struct {
	builder insight.Builder
	now     func() time.Time
	window  InsightWindowFetcher // 可选：日志、链路、服务三页的结论跟顶栏的时间；nil 时一律用快照
}

// InsightWindowFetcher 日志、链路、服务三页那句结论：页面给了时间窗时，按窗口从 Agent 现查
// （与页面上的柱图、服务统计同一套查询；窗口写法与页面相同，落到同一份缓存）
type InsightWindowFetcher interface {
	APMIn(ctx context.Context, clusterID string, w command.TimeWindow, parts apmwindow.Parts) (*model.APMWindow, error)
	LogsIn(ctx context.Context, clusterID string, w command.TimeWindow, f model.LogsFilter) (*model.LogsWindow, error)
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
func (h *InsightHandler) insightWindow(r *http.Request, def time.Duration) (insightRange, error) {
	q := r.URL.Query()
	if s := q.Get("since"); s != "" && q.Get("from") == "" {
		d, err := command.ParseSince(s)
		if err != nil || d <= 0 || d > MaxTimeWindow {
			return insightRange{}, errors.New("since 写法不对或超出上限")
		}
		to := h.now().UTC()
		return insightRange{from: to.Add(-d), to: to, agent: command.TimeWindow{Since: s}, given: true}, nil
	}
	from, to, err := ParseTimeWindow(r, def, h.now())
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
	case insight.ScopeTraces, insight.ScopeServices, insight.ScopeMap, insight.ScopeService:
		return apm.SnapshotWindow
	}
	return 0
}

// windowed 页面给了时间窗、且快照不是这段时间的数（终点不在现在，或比快照覆盖的长）时为 true；日志页给了就为 true
func (h *InsightHandler) windowed(scope string, rng insightRange) bool {
	if h.window == nil || !rng.given {
		return false
	}
	if scope == insight.ScopeLogs {
		return true // 快照的摘要只数应用日志，页面的柱图两类都数：一律与柱图同一个查询，两处才对得上
	}
	snap := snapshotSpan(scope)
	if snap == 0 {
		return false
	}
	return h.now().Sub(rng.to) > time.Minute || rng.to.Sub(rng.from) > snap+time.Minute
}

// partsFor 这一页的结论除了服务统计还用到哪几样（与那一页本身要的相同，落到同一份结果）
func partsFor(scope string) apmwindow.Parts {
	return apmwindow.Parts{Topology: scope != insight.ScopeServices, Operations: scope == insight.ScopeService}
}

// ForScope 某个 scope 的处理函数
func (h *InsightHandler) ForScope(scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		clusterID := ClusterIDFromQuery(r)
		if clusterID == "" {
			WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
			return
		}
		rng, err := h.insightWindow(r, defaultWindowFor(scope))
		if err != nil {
			WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
			return
		}
		env, ok := envParam(r)
		if !ok {
			WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "env 太长")
			return
		}
		group, ok := EnvGroupParam(r)
		if !ok {
			WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, EnvGroupInvalid)
			return
		}
		ns, ok := namespaceParam(r)
		if !ok {
			WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "namespace 太长")
			return
		}
		loc, ok := viewerZone(r)
		if !ok {
			WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "tz 要用 IANA 时区名，如 Asia/Tokyo")
			return
		}
		req := insight.Request{
			Scope: scope, ClusterID: clusterID, Key: r.URL.Query().Get("key"), From: rng.from, To: rng.to, Loc: loc,
			Window: r.URL.Query().Get("window"), Service: r.URL.Query().Get("service"), Namespace: ns, ErrorClass: r.URL.Query().Get("class"), Env: env, EnvGroup: group,
		}
		logsFilter := model.LogsFilter{}
		if scope == insight.ScopeLogs {
			var msg string
			if logsFilter, msg = logsInsightFilter(r, ns, env); msg != "" {
				WriteViewError(w, http.StatusForbidden, CodeForbiddenField, msg)
				return
			}
		}
		// 日志页带了筛选时，快照里的摘要（不分筛选）说不了这组条件下的数：一律按窗口与筛选现查（与柱图同一组参数）
		if h.windowed(scope, rng) || h.window != nil && logsFilter.Any() {
			var werr error
			if scope == insight.ScopeLogs {
				req.Logs, werr = h.window.LogsIn(r.Context(), clusterID, rng.agent, logsFilter)
			} else {
				req.APM, werr = h.window.APMIn(r.Context(), clusterID, rng.agent, partsFor(scope))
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
		ctx, done := telemetry.Step(r.Context(), "assemble insights."+scope)
		out, err := h.builder.Build(ctx, req)
		done(err)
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

// logsInsightFilter 日志页那句结论的筛选：与柱图同一组（服务、命名空间、级别、关键词、环境）；按关键词数要 logs.read（与柱图同一条），
// 没有时 msg 非空；容器日志要 pod.logs.read 才数进来
func logsInsightFilter(r *http.Request, ns, env *string) (model.LogsFilter, string) {
	q := r.URL.Query()
	f := model.LogsFilter{Service: q.Get("service"), Level: q.Get("level"), Query: q.Get("query"), Env: env, EnvGroup: q.Get("env_group")}
	if ns != nil {
		f.Namespace = *ns
	}
	if f.Query != "" && !middleware.Allowed(middleware.GetPrincipal(r.Context()).Level, middleware.PermLogsRead) {
		return f, "按关键词统计要有查看日志正文的权限"
	}
	if f.Query != "" {
		f.Kind = LogKindOf(r)
	}
	return f, ""
}
