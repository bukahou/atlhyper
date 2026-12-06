package chainsource

import (
	"context"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/slo"
)

// 故障链按事件自己的时间轴取的历史曲线（服务、入口、依赖一律经 Agent 按格取）。
// 这一段已经过去（终点早于现在 settledAfter 以上）时结果不再变，缓存 settledTTL；还在进行的缓存 liveHistoryTTL：
// 进行中的时间轴终点每格（1 或 5 分钟）才往后挪一次，页面每 30 秒刷新，缓存一分钟让同一格里的几次刷新不重查
const (
	settledTTL     = 10 * time.Minute
	settledAfter   = 2 * time.Minute
	liveHistoryTTL = time.Minute
)

func (r *AgentEvidenceReader) historyTTL(to time.Time) time.Duration {
	if to.Before(r.now().Add(-settledAfter)) {
		return settledTTL
	}
	return liveHistoryTTL
}

func stepSeconds(step time.Duration) int { return int(step / time.Second) }

// ServiceSeries 一个服务（命名空间 + 链路里的名字）在 [from, to] 里按格的统计（与服务详情的曲线同一个子动作，格宽由调用方给）
func (r *AgentEvidenceReader) ServiceSeries(ctx context.Context, clusterID, namespace, service string, from, to time.Time, step time.Duration) (*apm.ServiceTimeSeries, error) {
	var out apm.ServiceTimeSeries
	p := command.QueryTracesParams{SubAction: command.TraceServiceSeries, Service: service, Namespace: namespace, TimeWindow: window(from, to), StepSeconds: stepSeconds(step)}
	if err := r.q.RunInto(ctx, clusterID, command.ActionQueryTraces, p, r.historyTTL(to), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// IngressSeries 各入口（按后端服务的键）在 [from, to) 里按格的请求数与错误率（百分数）
func (r *AgentEvidenceReader) IngressSeries(ctx context.Context, clusterID string, from, to time.Time, step time.Duration) ([]slo.SLOHistoryPoint, error) {
	var out []slo.SLOHistoryPoint
	w := window(from, to)
	p := command.QueryMetricsParams{SubAction: command.MetricsIngressSeries, StartTime: w.StartTime, EndTime: w.EndTime, StepSeconds: stepSeconds(step)}
	if err := r.q.RunInto(ctx, clusterID, command.ActionQueryMetrics, p, r.historyTTL(to), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// EdgeSeries 调用方在这个命名空间里的调用关系在 [from, to] 里按格的调用次数与 P95
func (r *AgentEvidenceReader) EdgeSeries(ctx context.Context, clusterID, namespace string, from, to time.Time, step time.Duration) (*apm.EdgeSeries, error) {
	var out apm.EdgeSeries
	p := command.QueryTracesParams{SubAction: command.TraceEdgeSeries, Namespace: namespace, TimeWindow: window(from, to), StepSeconds: stepSeconds(step)}
	if err := r.q.RunInto(ctx, clusterID, command.ActionQueryTraces, p, r.historyTTL(to), &out); err != nil {
		return nil, err
	}
	return &out, nil
}
