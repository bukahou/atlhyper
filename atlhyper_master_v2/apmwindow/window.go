// Package apmwindow 按时间窗查服务统计（服务列表、服务详情、拓扑、接口统计）：服务页顶栏选了别的时间、
// 结论接口、AI 的 query_service 共用这一处 —— 同一个时间写法换成同一组 Agent 参数，拿到的是同一个数。
// 经 Agent 的查询由调用方给（页面用带缓存的 agentquery.Runner；AI 的工具经带下发者的一层）。
package apmwindow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"golang.org/x/sync/errgroup"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// MaxWindowMinutes 观测查询的时间窗上限，与前端最长的预设（30d）一致。
// ClickHouse 由 dev / prod 共用：不设上限时一个请求就能拖慢所有环境
const MaxWindowMinutes = 30 * 24 * 60

// ErrDecode Agent 返回的结果解析不了
var ErrDecode = errors.New("Station 返回的链路统计解析不了")

// Querier 经 Agent 的只读查询（agentquery.Runner 满足）
type Querier interface {
	RunInto(ctx context.Context, clusterID, action string, q command.QueryParams, ttl time.Duration, out any) error
}

// ClampMinutes 超过上限按上限
func ClampMinutes(m int) int {
	return min(m, MaxWindowMinutes)
}

// ParseMinutes 时间范围（15m、1h、720h、7d）→ 分钟数，超过上限按上限；不合法时 ok 为假
func ParseMinutes(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	d, err := command.ParseSince(s)
	if err != nil || d < time.Minute {
		return 0, false
	}
	return ClampMinutes(int(d.Minutes())), true
}

// 已经过去的一段（终点早于现在 settledAfter 以上，数据都到齐了）结果不再变，留久一些
const (
	settledAfter = 2 * time.Minute
	settledTTL   = 10 * time.Minute
)

// CacheTTL 按窗口长短定缓存期：窗口越长，数据越不会在几十秒内变化
func CacheTTL(minutes int) time.Duration {
	switch {
	case minutes <= 60:
		return 30 * time.Second
	case minutes <= 360:
		return 2 * time.Minute
	case minutes <= 1440:
		return 5 * time.Minute
	default:
		return 10 * time.Minute
	}
}

// Window 页面的时间写法（time_range，或成对的 start / end）→ 发给 Agent 的时间窗与缓存期。
// 默认（不给或 15m）返回 nil：快照覆盖的窗口，沿用快照。写法不对时 msg 非空
func Window(timeRange, start, end string) (w *command.TimeWindow, ttl time.Duration, msg string) {
	if start != "" && end != "" {
		ttl := 30 * time.Second
		if t, err := time.Parse(time.RFC3339Nano, end); err == nil && time.Since(t) > settledAfter {
			ttl = settledTTL
		}
		return &command.TimeWindow{StartTime: start, EndTime: end}, ttl, ""
	}
	if timeRange == "" || timeRange == "15m" {
		return nil, 0, ""
	}
	minutes, ok := ParseMinutes(timeRange)
	if !ok {
		return nil, 0, "time_range 写法不对"
	}
	return &command.TimeWindow{Since: fmt.Sprintf("%dm", minutes)}, CacheTTL(minutes), ""
}

// Parts 服务统计之外还要哪几样（各是一条查询，页面用不上的不查；拓扑最重）
type Parts struct {
	Topology   bool // 服务之间的调用：依赖图、服务详情的上下游
	Operations bool // 接口统计：服务详情
}

// Fetch 按一个时间窗查服务统计与 parts 里要的几样，一起发出（同时跑几条由指令通道的上限管）
func Fetch(ctx context.Context, q Querier, clusterID string, w command.TimeWindow, ttl time.Duration, parts Parts) (*model.APMWindow, error) {
	win := &model.APMWindow{}
	g, gctx := errgroup.WithContext(ctx)
	fetch := func(subAction string, out any) {
		g.Go(func() error {
			return into(gctx, q, clusterID, command.QueryTracesParams{SubAction: subAction, TimeWindow: w}, ttl, out)
		})
	}
	fetch(command.TraceListServices, &win.Services)
	if parts.Topology {
		fetch(command.TraceTopology, &win.Topology)
	}
	if parts.Operations {
		fetch(command.TraceListOperations, &win.Operations)
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	return win, nil
}

// Series 一个时间窗的分桶曲线：给了服务时只查它（服务详情；env 非 nil 时只查这个环境的），否则查各服务的（服务列表）；
// truncated = 行数到了上限
func Series(ctx context.Context, q Querier, clusterID string, w command.TimeWindow, ttl time.Duration, service, namespace string, env *string) (series []cluster.APMServiceTimeSeries, truncated bool, err error) {
	if service != "" {
		var one apm.ServiceTimeSeries
		p := command.QueryTracesParams{SubAction: command.TraceServiceSeries, Service: service, Namespace: namespace, Env: env, TimeWindow: w}
		if err := into(ctx, q, clusterID, p, ttl, &one); err != nil {
			return nil, false, err
		}
		one.Service, one.Namespace = service, namespace
		if env != nil {
			one.Environment = *env
		}
		return model.ServiceSeriesOf([]apm.ServiceTimeSeries{one}), false, nil
	}
	var all apm.ServicesTimeSeries
	if err := into(ctx, q, clusterID, command.QueryTracesParams{SubAction: command.TraceServicesSeries, TimeWindow: w}, ttl, &all); err != nil {
		return nil, false, err
	}
	return model.ServiceSeriesOf(all.Services), all.Truncated, nil
}

// into 查一次并解析；查询本身的错误原样返回（由调用方归类），解析失败为 ErrDecode
func into(ctx context.Context, q Querier, clusterID string, p command.QueryTracesParams, ttl time.Duration, out any) error {
	var raw json.RawMessage
	if err := q.RunInto(ctx, clusterID, command.ActionQueryTraces, p, ttl, &raw); err != nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%w：%v", ErrDecode, err)
	}
	return nil
}

// Services 一个时间窗里各服务的统计（只查服务列表，不查拓扑）：服务详情的发布前后对比用
func Services(ctx context.Context, q Querier, clusterID string, w command.TimeWindow, ttl time.Duration) ([]apm.APMService, error) {
	var out []apm.APMService
	if err := into(ctx, q, clusterID, command.QueryTracesParams{SubAction: command.TraceListServices, TimeWindow: w}, ttl, &out); err != nil {
		return nil, err
	}
	return out, nil
}
