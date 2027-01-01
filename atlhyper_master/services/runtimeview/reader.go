package runtimeview

import (
	"context"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// readerTTL 同一段时间的运行时曲线缓存多久（故障链按慢档刷新）
const readerTTL = 30 * time.Second

// Querier 经 Agent 的只读查询（agentquery.Runner 满足）
type Querier interface {
	RunInto(ctx context.Context, clusterID, action string, q command.QueryParams, ttl time.Duration, out any) error
}

// Reader 经 Agent 取一个服务在一段时间里的运行时曲线（各 Pod 合计；故障链的「运行时」一行用）
type Reader struct{ q Querier }

// NewRuntimeReader 创建运行时曲线读取器
func NewRuntimeReader(q Querier) *Reader { return &Reader{q: q} }

// ServiceRuntime 见 chain.RuntimeSeriesReader
func (r *Reader) ServiceRuntime(ctx context.Context, clusterID, namespace, service string, from, to time.Time) (*apm.RuntimeData, error) {
	params := command.QueryMetricsParams{
		SubAction: command.MetricsGetRuntime, Service: service, Namespace: namespace,
		StartTime: from.UTC().Format(time.RFC3339), EndTime: to.UTC().Format(time.RFC3339),
	}
	var data apm.RuntimeData
	if err := r.q.RunInto(ctx, clusterID, command.ActionQueryMetrics, params, readerTTL, &data); err != nil {
		return nil, err
	}
	return &data, nil
}
