package observe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/sync/errgroup"

	"AtlHyper/atlhyper_master_v2/agentquery"
	"AtlHyper/atlhyper_master_v2/apmwindow"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

// FetchAPMWindow 服务页跟顶栏的时间：选了别的时间窗（time_range / start_time+end_time）时，按窗口从 Agent 现查服务统计与
// want.Parts 里要的（与链路页同一套查询，结果共用）；默认窗口（最近 15 分钟）的统计沿用快照。
// Series 时另查同一个时间窗的分桶曲线（默认窗口也查最近 15 分钟的），每点是那一桶里的请求。
// 起止按结果是几点查的写（同一份结果会在一段时间里共用），⛔ 不按现在
func (h *ObserveHandler) FetchAPMWindow(r *http.Request, clusterID string, want handler.APMRequest) (*model.APMWindow, error) {
	q := r.URL.Query()
	window, ttl, msg := traceWindow(q.Get("time_range"), q.Get("start_time"), q.Get("end_time"))
	if msg != "" {
		return nil, &handler.WindowError{Status: http.StatusBadRequest, Code: string(handler.CodeInvalidParams), Message: msg}
	}
	if window == nil && !want.Series {
		return nil, nil
	}
	ctx, age := agentquery.TrackAge(r.Context())
	win := &model.APMWindow{}
	var series []cluster.APMServiceTimeSeries
	g, gctx := errgroup.WithContext(ctx)
	if window != nil {
		g.Go(func() (err error) {
			win, err = h.apmWindow(gctx, clusterID, *window, ttl, want.Parts)
			return err
		})
	}
	sw, sttl := window, ttl
	if sw == nil {
		minutes := int(apm.SnapshotWindow.Minutes())
		sw, sttl = &command.TimeWindow{Since: fmt.Sprintf("%dm", minutes)}, cacheTTLForMinutes(minutes)
	}
	if want.Series {
		g.Go(func() (err error) {
			series, err = h.apmSeries(gctx, clusterID, *sw, sttl, want.Service, want.Namespace, want.Env)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	win.Series = series
	rng := dataWindowOf(*sw, age.Or(time.Now()))
	win.Range = &rng
	return win, nil
}

// dataWindowOf 指令的时间窗换成页面照写的起止：since 按现在往前算，给了起止照用
func dataWindowOf(w command.TimeWindow, now time.Time) model.DataWindow {
	if w.StartTime != "" {
		from, err1 := time.Parse(time.RFC3339Nano, w.StartTime)
		to, err2 := time.Parse(time.RFC3339Nano, w.EndTime)
		if err1 == nil && err2 == nil {
			return model.WindowBetween(from, to)
		}
	}
	m, _ := parseTimeRangeMinutes(w.Since)
	return model.WindowLast(m, now)
}

// APMQuerier 经 Agent 的只读查询（带缓存与合并），给别的模块按时间窗查服务统计用（与服务页同一条通道）
func (h *ObserveHandler) APMQuerier() apmwindow.Querier { return h.queries }

// apmSeries 一个时间窗的分桶曲线：给了服务时只查它（服务详情），否则查各服务的（服务列表）
func (h *ObserveHandler) apmSeries(ctx context.Context, clusterID string, window command.TimeWindow, ttl time.Duration, service, namespace string, env *string) ([]cluster.APMServiceTimeSeries, error) {
	series, truncated, err := apmwindow.Series(ctx, h.queries, clusterID, window, ttl, service, namespace, env)
	if err != nil {
		return nil, windowError(err)
	}
	if truncated {
		log.Warn("各服务的曲线行数到了上限，后面的服务没有曲线", "cluster", clusterID, "services", len(series))
	}
	return series, nil
}

// APMIn 结论接口用：按时间窗现查服务统计与 parts 里要的。窗口与页面的 time_range / start_time / end_time
// 同一规则换算（traceWindow），发给 Agent 的参数与页面相同，落到同一份缓存；是快照覆盖的窗口时返回 nil（沿用快照）
func (h *ObserveHandler) APMIn(ctx context.Context, clusterID string, w command.TimeWindow, parts apmwindow.Parts) (*model.APMWindow, error) {
	window, ttl, msg := traceWindow(w.Since, w.StartTime, w.EndTime)
	if msg != "" {
		return nil, &handler.WindowError{Status: http.StatusBadRequest, Code: string(handler.CodeInvalidParams), Message: msg}
	}
	if window == nil {
		return nil, nil
	}
	return h.apmWindow(ctx, clusterID, *window, ttl, parts)
}

// LogsIn 结论接口用：按时间窗与页面的筛选统计日志条数与错误条数（与日志页柱图同一个查询、同一种窗口写法与筛选；错误按级别类别表）
func (h *ObserveHandler) LogsIn(ctx context.Context, clusterID string, w command.TimeWindow, f model.LogsFilter) (*model.LogsWindow, error) {
	params, minutes, msg := histogramWindow(w.Since, w.StartTime, w.EndTime)
	if msg != "" {
		return nil, &handler.WindowError{Status: http.StatusBadRequest, Code: string(handler.CodeInvalidParams), Message: msg}
	}
	params.SubAction = command.LogsHistogram
	applyLogsFilter(&params, f)
	if err := params.Validate(); err != nil {
		return nil, &handler.WindowError{Status: http.StatusBadRequest, Code: string(handler.CodeInvalidParams), Message: err.Error()}
	}
	raw, err := h.queries.run(ctx, clusterID, command.ActionQueryLogs, params, cacheTTLForMinutes(minutes))
	if err != nil {
		return nil, windowError(err)
	}
	var hist logmodel.HistogramResult
	if err := json.Unmarshal(raw, &hist); err != nil {
		return nil, &handler.WindowError{Status: http.StatusBadGateway, Code: string(handler.CodeUpstreamUnavailable), Message: "Station 返回的日志统计解析不了"}
	}
	var c logmodel.LevelCounts
	var total int64
	for _, b := range hist.Buckets {
		c.Add(b.Severity, b.Count)
		total += b.Count
	}
	return &model.LogsWindow{Total: total, Errors: c.Error}, nil
}

// apmWindow 按一个时间窗查服务统计与 parts 里要的：与 AI 的 query_service 同一处（apmwindow）
func (h *ObserveHandler) apmWindow(ctx context.Context, clusterID string, window command.TimeWindow, ttl time.Duration, parts apmwindow.Parts) (*model.APMWindow, error) {
	win, err := apmwindow.Fetch(ctx, h.queries, clusterID, window, ttl, parts)
	if err != nil {
		return nil, windowError(err)
	}
	return win, nil
}

// windowError 查询错误 → 状态码与原因代码（与 writeQueryError 同一套归类）
func windowError(err error) error {
	var invalid *invalidQueryError
	if errors.As(err, &invalid) {
		return &handler.WindowError{Status: http.StatusBadRequest, Code: string(handler.CodeInvalidParams), Message: invalid.reason}
	}
	var agentErr *agentQueryError
	if errors.As(err, &agentErr) {
		status, message := agentFailureResponse(agentErr.code)
		return &handler.WindowError{Status: status, Code: agentErr.code, Message: message}
	}
	switch {
	case errors.Is(err, apmwindow.ErrDecode):
		return &handler.WindowError{Status: http.StatusBadGateway, Code: string(handler.CodeUpstreamUnavailable), Message: "Station 返回的链路统计解析不了"}
	case errors.Is(err, model.ErrClusterOffline):
		return &handler.WindowError{Status: http.StatusServiceUnavailable, Code: string(handler.CodeClusterOffline), Message: "集群不在线"}
	case errors.Is(err, context.DeadlineExceeded):
		return &handler.WindowError{Status: http.StatusGatewayTimeout, Code: string(handler.CodeUpstreamTimeout), Message: "等待 Station 结果超时"}
	}
	return &handler.WindowError{Status: http.StatusBadGateway, Code: string(handler.CodeUpstreamUnavailable), Message: "查询失败"}
}
