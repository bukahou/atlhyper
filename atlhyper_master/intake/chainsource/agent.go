// Package chainsource 经 Agent 取的几样数：接口统计、数据库语句统计、一段时间里的日志（故障链证据）、谁在用，一个服务一段时间的统计（方案判服务指标）。
// 子动作与页面用的同一套（缓存也在同一个 agentquery.Runner 里），时间段由调用方给（故障链的时间轴）。
package chainsource

import (
	"context"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
	"AtlHyper/model_v3/metrics"
)

// readerTTL 同一段时间的结果缓存多久（点一环的证据时常连着点几次）
const readerTTL = 30 * time.Second

// Querier 经 Agent 的只读查询（agentquery.Runner 满足）
type Querier interface {
	RunInto(ctx context.Context, clusterID, action string, q command.QueryParams, ttl time.Duration, out any) error
}

// AgentEvidenceReader 经 Agent 取证据用的统计与日志
type AgentEvidenceReader struct {
	q   Querier
	now func() time.Time
}

// NewAgentEvidenceReader 创建读取器
func NewAgentEvidenceReader(q Querier) *AgentEvidenceReader {
	return &AgentEvidenceReader{q: q, now: time.Now}
}

func window(from, to time.Time) command.TimeWindow {
	return command.TimeWindow{StartTime: from.UTC().Format(time.RFC3339), EndTime: to.UTC().Format(time.RFC3339)}
}

// Operations 各服务各接口（服务端 Span）在这段时间的统计
func (r *AgentEvidenceReader) Operations(ctx context.Context, clusterID string, from, to time.Time) ([]apm.OperationStats, error) {
	var out []apm.OperationStats
	p := command.QueryTracesParams{SubAction: command.TraceListOperations, TimeWindow: window(from, to)}
	if err := r.q.RunInto(ctx, clusterID, command.ActionQueryTraces, p, readerTTL, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// DBStats 一个服务（命名空间 + 链路里的名字）调数据库按语句（操作 + 表）的统计；namespace 为空 = 不分命名空间
// （旧版 Agent 不认命名空间，按服务名查）
func (r *AgentEvidenceReader) DBStats(ctx context.Context, clusterID, namespace, service string, from, to time.Time) ([]apm.DBOperationStats, error) {
	var out []apm.DBOperationStats
	p := command.QueryTracesParams{SubAction: command.TraceDBStats, Service: service, Namespace: namespace, TimeWindow: window(from, to)}
	if err := r.q.RunInto(ctx, clusterID, command.ActionQueryTraces, p, readerTTL, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Logs 一个服务在这段时间里的应用日志（新的在前，最多 limit 条；认不出是哪个服务时也不带容器日志）
func (r *AgentEvidenceReader) Logs(ctx context.Context, clusterID, namespace, service string, from, to time.Time, limit int) ([]logmodel.Entry, error) {
	var out logmodel.QueryResult
	p := command.QueryLogsParams{Service: service, Namespace: namespace, Kind: command.LogKindApp, Limit: limit, TimeWindow: window(from, to)}
	if err := r.q.RunInto(ctx, clusterID, command.ActionQueryLogs, p, readerTTL, &out); err != nil {
		return nil, err
	}
	return out.Logs, nil
}

// ProgramUsage 一台节点或机器（主机标识）在这段时间里谁在用
func (r *AgentEvidenceReader) ProgramUsage(ctx context.Context, clusterID, host string, from, to time.Time) (metrics.ProgramUsage, error) {
	var out metrics.ProgramUsage
	span := window(from, to)
	p := command.QueryMetricsParams{SubAction: command.MetricsProgramUsage, NodeName: host, StartTime: span.StartTime, EndTime: span.EndTime}
	err := r.q.RunInto(ctx, clusterID, command.ActionQueryMetrics, p, readerTTL, &out)
	return out, err
}

// ServiceStats 一个服务（命名空间 + 链路里的名字 + 环境）在这段时间的统计（与服务列表同一个子动作）；这段时间里没有它的请求时为 nil。
// env 为 nil 时只有一个环境有数据才取它，几个环境都有时为 nil（认不准，不随手取一行）
func (r *AgentEvidenceReader) ServiceStats(ctx context.Context, clusterID, namespace, service string, env *string, from, to time.Time) (*apm.APMService, error) {
	var out []apm.APMService
	p := command.QueryTracesParams{SubAction: command.TraceListServices, TimeWindow: window(from, to)}
	if err := r.q.RunInto(ctx, clusterID, command.ActionQueryTraces, p, readerTTL, &out); err != nil {
		return nil, err
	}
	return pickServiceStats(out, namespace, service, env), nil
}

// pickServiceStats 服务清单里这个服务的那一行（规则见 ServiceStats）
func pickServiceStats(rows []apm.APMService, namespace, service string, env *string) *apm.APMService {
	var hit *apm.APMService
	n := 0
	for i := range rows {
		if rows[i].Namespace != namespace || rows[i].Name != service {
			continue
		}
		if env != nil {
			if rows[i].Environment == *env {
				return &rows[i]
			}
			continue
		}
		hit = &rows[i]
		n++
	}
	if n != 1 {
		return nil
	}
	return hit
}
