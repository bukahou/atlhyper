// atlhyper_master_v2/gateway/handler/observe_logs.go
// Logs 信号域 Handler 方法
package observe

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/agentquery"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

// logsQueryBody 日志查询的请求体
type logsQueryBody struct {
	ClusterID string `json:"cluster_id"`
	Query     string `json:"query,omitempty"`
	Service   string `json:"service,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	// Env 不带 = 全部环境；带了（含空串 = 未标环境）只要这个环境的
	Env *string `json:"env,omitempty"`
	// EnvGroup 只要这一组环境的（apm.EnvGroupOf）；不带 = 不按组筛
	EnvGroup string `json:"env_group,omitempty"`
	Level    string `json:"level,omitempty"`
	Scope    string `json:"scope,omitempty"`
	// Kind 只看哪一种来源（command.LogKindApp / LogKindContainer）；不带 = 看得到的都要
	Kind      string `json:"kind,omitempty"`
	TraceID   string `json:"trace_id,omitempty"`
	SpanID    string `json:"span_id,omitempty"`
	Limit     int    `json:"limit,omitempty"`
	Offset    int    `json:"offset,omitempty"`
	Since     string `json:"since,omitempty"`
	StartTime string `json:"start_time,omitempty"`
	EndTime   string `json:"end_time,omitempty"`
}

// params 转成下发给 Agent 的日志列表查询
func (b logsQueryBody) params() command.QueryLogsParams {
	return command.QueryLogsParams{
		SubAction:  command.LogsList,
		TimeWindow: command.TimeWindow{Since: b.Since, StartTime: b.StartTime, EndTime: b.EndTime},
		Query:      b.Query,
		Service:    b.Service,
		Namespace:  b.Namespace,
		Env:        b.Env,
		EnvGroup:   b.EnvGroup,
		Level:      b.Level,
		Scope:      b.Scope,
		TraceID:    b.TraceID,
		SpanID:     b.SpanID,
		Limit:      b.Limit,
		Offset:     b.Offset,
	}
}

// LogsQuery POST /api/v2/observe/logs/query
//
// 所有日志查询统一走 Command → Agent → ClickHouse（Kibana 模式）
// 日志不缓存在 Master 内存中，按需实时查询
func (h *ObserveHandler) LogsQuery(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	// 请求体只认这些字段：⛔ 不把浏览器给的任意键（含子动作）带给 Agent
	var body logsQueryBody
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeInvalidQuery(w, "invalid JSON body")
		return
	}
	if body.ClusterID == "" {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}
	params := body.params()
	kind, ok := logSourceOf(w, r, body.Kind, true)
	if !ok {
		return
	}
	params.Kind = kind
	window, msg := pinLogsWindow(&params, time.Now())
	if msg != "" {
		writeInvalidQuery(w, msg)
		return
	}
	if err := params.Validate(); err != nil {
		writeInvalidQuery(w, err.Error())
		return
	}
	raw, err := h.queries.run(r.Context(), body.ClusterID, command.ActionQueryLogs, params, 0)
	if err != nil {
		writeQueryError(w, err)
		return
	}
	var page logsPage
	if err := json.Unmarshal(raw, &page.QueryResult); err != nil {
		handler.WriteViewError(w, http.StatusBadGateway, handler.CodeUpstreamUnavailable, "Station 返回的日志无法解析")
		return
	}
	for i := range page.Logs {
		page.Logs[i].Request = logmodel.RequestOf(page.Logs[i].Attributes)
	}
	page.Window, page.MaxRows = window, command.MaxLogRows
	if next := params.Offset + len(page.Logs); len(page.Logs) > 0 && int64(next) < page.Total && next < command.MaxLogRows {
		page.NextOffset = &next
	}
	handler.WriteJSON(w, http.StatusOK, map[string]any{"message": "获取成功", "data": page})
}

// logSources 两种来源各有几条；说不出来时为 null（正按另一种筛着）
type logSources struct {
	App       *int64 `json:"app"`
	Container *int64 `json:"container"`
}

// logSourcesOf 没有服务名的是容器输出，其余是应用自己报的
func logSourcesOf(kind string, h *logmodel.HistogramResult) logSources {
	switch kind {
	case command.LogKindApp:
		return logSources{App: &h.Total, Container: h.ContainerLogs}
	case command.LogKindContainer:
		return logSources{Container: &h.Total}
	}
	var container int64
	for _, s := range h.Services {
		if s.Service == "" {
			container += s.Count
		}
	}
	app := h.Total - container
	return logSources{App: &app, Container: &container}
}

// logSourceOf 要哪一种来源：没有点名的看这个人读得到哪些；readsText 时（读正文、按关键词数）点名要容器输出的要 pod.logs.read。
// 写错的写 400、没有权限的写 403，ok 为假
func logSourceOf(w http.ResponseWriter, r *http.Request, asked string, readsText bool) (string, bool) {
	allowed := command.LogKindAll
	if readsText {
		allowed = handler.LogKindOf(r)
	}
	switch asked {
	case "":
		if !readsText {
			return "", true
		}
		return allowed, true
	case command.LogKindApp:
		return asked, true
	case command.LogKindContainer:
		if allowed != command.LogKindAll {
			handler.WriteViewError(w, http.StatusForbidden, handler.CodeForbiddenField, "看容器输出的正文要 pod.logs.read")
			return "", false
		}
		return asked, true
	}
	writeInvalidQuery(w, "kind 只能是 app（应用日志）或 container（容器输出）；不带时两类都要")
	return "", false
}

// logsPage 日志列表的一页：Agent 的结果，加上这一页取的哪段时间、下一页从第几条起
type logsPage struct {
	logmodel.QueryResult
	// Window 这一页取的哪段时间（绝对时刻）：页面暂停刷新、往前翻时按它固定住；按链路查、不带时间窗时为 null
	Window *logsWindow `json:"window"`
	// NextOffset 下一页的 offset；没有更早的、或已到 MaxRows 时为 null
	NextOffset *int `json:"nextOffset"`
	// MaxRows 最多往前翻到第几条
	MaxRows int `json:"maxRows"`
}

type logsWindow struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// pinLogsWindow 日志列表的时间窗定成绝对的起止：给了起止照用；给了 since（或都没给、默认 logmodel.DefaultWindow）换成「now 往前多久 → now」；
// 按链路查、不带时间窗时不加时间条件（返回 nil）
func pinLogsWindow(p *command.QueryLogsParams, now time.Time) (*logsWindow, string) {
	if p.TraceID != "" && p.Since == "" && p.StartTime == "" && p.EndTime == "" {
		return nil, ""
	}
	return pinWindow(&p.TimeWindow, now)
}

// pinWindow 同上，一定有时间窗的
func pinWindow(p *command.TimeWindow, now time.Time) (*logsWindow, string) {
	if p.StartTime != "" || p.EndTime != "" {
		from, err1 := time.Parse(time.RFC3339Nano, p.StartTime)
		to, err2 := time.Parse(time.RFC3339Nano, p.EndTime)
		if err1 != nil || err2 != nil || to.Before(from) {
			return nil, "start_time / end_time 要成对、是 RFC 3339 时间，且起点不晚于终点"
		}
		p.Since = ""
		return &logsWindow{From: from.UTC(), To: to.UTC()}, ""
	}
	since := p.Since
	if since == "" {
		since = defaultLogsSince()
	}
	m, ok := parseTimeRangeMinutes(since)
	if !ok {
		return nil, "since 格式不合法（如 15m、1h、24h）"
	}
	to := now.UTC().Truncate(time.Millisecond)
	from := to.Add(-time.Duration(m) * time.Minute)
	p.Since, p.StartTime, p.EndTime = "", from.Format(time.RFC3339Nano), to.Format(time.RFC3339Nano)
	return &logsWindow{From: from, To: to}, ""
}

// LogsHistogram GET /api/v2/observe/logs/histogram
//
// 直方图始终走 ClickHouse 聚合查询，返回 ~30 个预聚合桶
func (h *ObserveHandler) LogsHistogram(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	clusterID, ok := requireClusterID(r)
	if !ok {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}

	q := r.URL.Query()
	// 柱图本身 0 级可看；按关键词数等于在读正文（能逐个试出正文里有没有某个词），要 logs.read
	if q.Get("query") != "" && !middleware.Allowed(middleware.GetPrincipal(r.Context()).Level, middleware.PermLogsRead) {
		handler.WriteViewError(w, http.StatusForbidden, handler.CodeForbiddenField, "按关键词统计要有查看日志正文的权限")
		return
	}
	params, minutes, msg := histogramWindow(q.Get("since"), q.Get("start_time"), q.Get("end_time"))
	if msg != "" {
		writeInvalidQuery(w, msg)
		return
	}
	params.SubAction = command.LogsHistogram
	// 按关键词数：容器日志要 pod.logs.read 才数进来
	kind, ok := logSourceOf(w, r, q.Get("kind"), q.Get("query") != "")
	if !ok {
		return
	}
	filter := model.LogsFilter{Service: q.Get("service"), Namespace: q.Get("namespace"), Level: q.Get("level"), Query: q.Get("query"), EnvGroup: q.Get("env_group")}
	if q.Has("env") { // 带了（含空值 = 未标环境）才按环境筛；长度由指令的 Validate 核对
		env := q.Get("env")
		filter.Env = &env
	}
	filter.Kind = kind
	applyLogsFilter(&params, filter)
	params.Scope = q.Get("scope")
	if err := params.Validate(); err != nil {
		writeInvalidQuery(w, err.Error())
		return
	}

	ctx, age := agentquery.TrackAge(r.Context())
	raw, err := h.queries.run(ctx, clusterID, command.ActionQueryLogs, params, cacheTTLForMinutes(minutes))
	if err != nil {
		writeQueryError(w, err)
		return
	}
	var view struct {
		logmodel.HistogramResult
		// Services 盖过 Agent 给的那一项：按（服务，环境）一行，带上同名时靠什么分开
		Services []model.LogServiceFacet `json:"services"`
		Window   model.DataWindow        `json:"window"`
		Sources  logSources              `json:"sources"`
	}
	if err := json.Unmarshal(raw, &view.HistogramResult); err != nil {
		handler.WriteViewError(w, http.StatusBadGateway, handler.CodeUpstreamUnavailable, "Station 返回的柱图无法解析")
		return
	}
	if view.Environments == nil {
		view.Environments = []logmodel.EnvironmentCount{} // 旧版 Agent 不带：没有环境选项
	}
	view.Services, view.Sources = model.LogServiceFacetsOf(view.HistogramResult.Services), logSourcesOf(params.Kind, &view.HistogramResult)
	asOf := age.Or(time.Now()) // 这份结果是几点查的
	view.Window = dataWindowOf(params.TimeWindow, asOf)
	if params.Since == "" && params.StartTime == "" {
		view.Window = model.WindowLast(minutes, asOf) // 都没给：默认的 15 分钟
	}
	handler.WriteJSON(w, http.StatusOK, map[string]any{"message": "获取成功", "data": view})
}

// applyLogsFilter 柱图的筛选条件写进指令：柱图与日志页那句结论走这同一处（参数相同，落到同一份缓存）
func applyLogsFilter(p *command.QueryLogsParams, f model.LogsFilter) {
	p.Service, p.Namespace, p.Level, p.Query, p.Env, p.EnvGroup, p.Kind = f.Service, f.Namespace, f.Level, f.Query, f.Env, f.EnvGroup, f.Kind
}

// defaultLogsSince 不给时间时的 since（logmodel.DefaultWindow）
func defaultLogsSince() string {
	return fmt.Sprintf("%dm", int(logmodel.DefaultWindow/time.Minute))
}

// histogramWindow 柱图（与日志页那句结论）的时间窗：since 换成分钟数（超过上限按上限），给了起止时刻时照用；
// minutes 是窗口长度（定缓存期），都不给时 logmodel.DefaultWindow（Agent 的默认同一个）
func histogramWindow(since, start, end string) (command.QueryLogsParams, int, string) {
	params := command.QueryLogsParams{TimeWindow: command.TimeWindow{StartTime: start, EndTime: end}}
	minutes := int(logmodel.DefaultWindow / time.Minute)
	if since != "" {
		m, ok := parseTimeRangeMinutes(since)
		if !ok {
			return params, 0, "since 格式不合法（如 15m、1h、24h）"
		}
		params.Since = fmt.Sprintf("%dm", m)
		minutes = m
	} else if start != "" {
		// 绝对时间：按跨度定缓存期
		if startT, err := time.Parse(time.RFC3339Nano, start); err == nil {
			if endT, err := time.Parse(time.RFC3339Nano, end); err == nil {
				minutes = int(endT.Sub(startT).Minutes())
			}
		}
	}
	return params, minutes, ""
}

type logsSummaryResponse struct {
	Message string           `json:"message"`
	Data    *logsSummaryView `json:"data"`
}

// logsSummaryView 快照里的日志摘要，带上它数的是哪段时间（Agent 每轮数最近 SummaryWindow）
type logsSummaryView struct {
	logmodel.Summary
	Window model.DataWindow `json:"window"`
}

// LogsSummary GET /api/v2/observe/logs/summary (Dashboard: 快照直读)
func (h *ObserveHandler) LogsSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	clusterID, ok := requireClusterID(r)
	if !ok {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}

	otel, err := h.querySvc.GetOTelSnapshot(r.Context(), clusterID)
	if err != nil || otel == nil || otel.LogsSummary == nil {
		writeSnapshotMissing(w, err)
		return
	}
	out := *otel.LogsSummary // 快照共用，不改原件
	if out.LatestAt != nil && out.LatestAt.Unix() <= 0 {
		out.LatestAt = nil // 旧版 Agent 在没有日志时给纪元起点
	}
	view := &logsSummaryView{Summary: out, Window: model.WindowLast(int(logmodel.SummaryWindow/time.Minute), time.Now())}
	handler.WriteJSON(w, http.StatusOK, logsSummaryResponse{Message: "获取成功", Data: view})
}
