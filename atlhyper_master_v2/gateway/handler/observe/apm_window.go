package observe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

// FetchAPMWindow 服务页跟顶栏的时间：选了别的时间窗（time_range / start_time+end_time）时，按窗口从 Agent 现查服务统计与拓扑
// （与链路页同一套查询与缓存），Detail 时另查接口统计；默认窗口（最近 15 分钟）的统计沿用快照。
// Series 时另查同一个时间窗的分桶曲线（默认窗口也查最近 15 分钟的），每点是那一桶里的请求
func (h *ObserveHandler) FetchAPMWindow(r *http.Request, clusterID string, want handler.APMRequest) (*model.APMWindow, error) {
	q := r.URL.Query()
	window, ttl, msg := traceWindow(q.Get("time_range"), q.Get("start_time"), q.Get("end_time"))
	if msg != "" {
		return nil, &handler.WindowError{Status: http.StatusBadRequest, Code: string(handler.CodeInvalidParams), Message: msg}
	}
	var win *model.APMWindow
	if window != nil {
		var err error
		if win, err = h.apmWindow(r.Context(), clusterID, *window, ttl, want.Detail); err != nil {
			return nil, err
		}
	}
	if !want.Series {
		return win, nil
	}
	sw, sttl := window, ttl
	if sw == nil {
		minutes := int(apm.SnapshotWindow.Minutes())
		sw, sttl = &command.TimeWindow{Since: fmt.Sprintf("%dm", minutes)}, cacheTTLForMinutes(minutes)
	}
	series, err := h.apmSeries(r.Context(), clusterID, *sw, sttl, want.Service, want.Namespace)
	if err != nil {
		return nil, err
	}
	if win == nil {
		win = &model.APMWindow{}
	}
	win.Series = series
	return win, nil
}

// apmSeries 一个时间窗的分桶曲线：给了服务时只查它（服务详情），否则查各服务的（服务列表）
func (h *ObserveHandler) apmSeries(ctx context.Context, clusterID string, window command.TimeWindow, ttl time.Duration, service, namespace string) ([]cluster.APMServiceTimeSeries, error) {
	if service != "" {
		var one apm.ServiceTimeSeries
		p := command.QueryTracesParams{SubAction: command.TraceServiceSeries, Service: service, Namespace: namespace, TimeWindow: window}
		if err := h.queryInto(ctx, clusterID, p, ttl, &one); err != nil {
			return nil, err
		}
		one.Service, one.Namespace = service, namespace
		return model.ServiceSeriesOf([]apm.ServiceTimeSeries{one}), nil
	}
	var all apm.ServicesTimeSeries
	if err := h.queryInto(ctx, clusterID, command.QueryTracesParams{SubAction: command.TraceServicesSeries, TimeWindow: window}, ttl, &all); err != nil {
		return nil, err
	}
	if all.Truncated {
		log.Warn("各服务的曲线行数到了上限，后面的服务没有曲线", "cluster", clusterID, "services", len(all.Services))
	}
	return model.ServiceSeriesOf(all.Services), nil
}

// APMIn 结论接口用：按时间窗现查服务统计与拓扑（detail 时另查接口统计）。窗口与页面的 time_range / start_time / end_time
// 同一规则换算（traceWindow），发给 Agent 的参数与页面相同，落到同一份缓存；是快照覆盖的窗口时返回 nil（沿用快照）
func (h *ObserveHandler) APMIn(ctx context.Context, clusterID string, w command.TimeWindow, detail bool) (*model.APMWindow, error) {
	window, ttl, msg := traceWindow(w.Since, w.StartTime, w.EndTime)
	if msg != "" {
		return nil, &handler.WindowError{Status: http.StatusBadRequest, Code: string(handler.CodeInvalidParams), Message: msg}
	}
	if window == nil {
		return nil, nil
	}
	return h.apmWindow(ctx, clusterID, *window, ttl, detail)
}

// LogsIn 结论接口用：按时间窗统计日志条数与错误条数（与日志页柱图同一个查询、同一种窗口写法；错误按级别类别表）
func (h *ObserveHandler) LogsIn(ctx context.Context, clusterID string, w command.TimeWindow) (*model.LogsWindow, error) {
	params, minutes, msg := histogramWindow(w.Since, w.StartTime, w.EndTime)
	if msg != "" {
		return nil, &handler.WindowError{Status: http.StatusBadRequest, Code: string(handler.CodeInvalidParams), Message: msg}
	}
	params.SubAction = command.LogsHistogram
	raw, err := h.queries.run(ctx, clusterID, command.ActionQueryLogs, params, cacheTTLForMinutes(minutes))
	if err != nil {
		return nil, windowError(err)
	}
	var hist logmodel.HistogramResult
	if err := json.Unmarshal(raw, &hist); err != nil {
		return nil, &handler.WindowError{Status: http.StatusBadGateway, Code: string(handler.CodeUpstreamUnavailable), Message: "Agent 返回的日志统计解析不了"}
	}
	var c logmodel.LevelCounts
	var total int64
	for _, b := range hist.Buckets {
		c.Add(b.Severity, b.Count)
		total += b.Count
	}
	return &model.LogsWindow{Total: total, Errors: c.Error}, nil
}

// apmWindow 按一个时间窗查服务统计、拓扑（detail 时另查接口统计）
func (h *ObserveHandler) apmWindow(ctx context.Context, clusterID string, window command.TimeWindow, ttl time.Duration, detail bool) (*model.APMWindow, error) {
	win := &model.APMWindow{}
	if err := h.queryInto(ctx, clusterID, command.QueryTracesParams{SubAction: command.TraceListServices, TimeWindow: window}, ttl, &win.Services); err != nil {
		return nil, err
	}
	if err := h.queryInto(ctx, clusterID, command.QueryTracesParams{SubAction: command.TraceTopology, TimeWindow: window}, ttl, &win.Topology); err != nil {
		return nil, err
	}
	if detail {
		if err := h.queryInto(ctx, clusterID, command.QueryTracesParams{SubAction: command.TraceListOperations, TimeWindow: window}, ttl, &win.Operations); err != nil {
			return nil, err
		}
	}
	return win, nil
}

// queryInto 查一次并解析；失败按类别换成网关能写出的错误（不把 Agent 的原文交出去）
func (h *ObserveHandler) queryInto(ctx context.Context, clusterID string, params command.QueryTracesParams, ttl time.Duration, out any) error {
	raw, err := h.queries.run(ctx, clusterID, command.ActionQueryTraces, params, ttl)
	if err != nil {
		return windowError(err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return &handler.WindowError{Status: http.StatusBadGateway, Code: string(handler.CodeUpstreamUnavailable), Message: "Agent 返回的链路统计解析不了"}
	}
	return nil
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
	case errors.Is(err, model.ErrClusterOffline):
		return &handler.WindowError{Status: http.StatusServiceUnavailable, Code: string(handler.CodeClusterOffline), Message: "集群不在线"}
	case errors.Is(err, context.DeadlineExceeded):
		return &handler.WindowError{Status: http.StatusGatewayTimeout, Code: string(handler.CodeUpstreamTimeout), Message: "等待 Agent 结果超时"}
	}
	return &handler.WindowError{Status: http.StatusBadGateway, Code: string(handler.CodeUpstreamUnavailable), Message: "查询失败"}
}
