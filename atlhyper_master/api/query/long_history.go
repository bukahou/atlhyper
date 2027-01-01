// long_history.go 更长的历史：由主控存着的按小时、按天的统计回答（算法在 hourstats）。

package query

import (
	"context"
	"errors"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/slo"
	"AtlHyper/model_v3/apm"
)

// LongHistoryReader 主控自己存着的历史（hourstats.Service 满足）
type LongHistoryReader interface {
	MachineHistory(ctx context.Context, clusterID, node string, from, to time.Time) (*model.NodeMetricsHistoryResponse, error)
	ServiceHistory(ctx context.Context, clusterID, service string, scope apm.ServiceScope, from, to time.Time) (*model.ServiceHistory, error)
	// OperationsFrom 从 from 看起时，接口与调用从哪一刻起才有数（服务的统计留得更久）；从 from 起就有、与服务一起开始的为 nil
	OperationsFrom(clusterID string, from time.Time) *time.Time
	// EntryHistory 对外入口的 30 天、90 天（SLO 用）：各小时、各天合好的一份，一小时变一次
	EntryHistory(ctx context.Context, clusterID string) (*slo.EntryHistory, error)
}

// HistoryQuery 更长的历史（满足 service.QueryHistory）
type HistoryQuery struct {
	stored LongHistoryReader
}

// NewHistoryQuery 创建 HistoryQuery；stored 为 nil 时问到就报没有接上
func NewHistoryQuery(stored LongHistoryReader) *HistoryQuery { return &HistoryQuery{stored: stored} }

var errNoLongHistory = errors.New("更长的历史没有接上")

// MachineHistory 见 service.QueryHistory
func (q *HistoryQuery) MachineHistory(ctx context.Context, clusterID, node string, from, to time.Time) (*model.NodeMetricsHistoryResponse, error) {
	if q.stored == nil {
		return nil, errNoLongHistory
	}
	return q.stored.MachineHistory(ctx, clusterID, node, from, to)
}

// ServiceHistory 见 service.QueryHistory
func (q *HistoryQuery) ServiceHistory(ctx context.Context, clusterID, service string, scope apm.ServiceScope, from, to time.Time) (*model.ServiceHistory, error) {
	if q.stored == nil {
		return nil, errNoLongHistory
	}
	return q.stored.ServiceHistory(ctx, clusterID, service, scope, from, to)
}

// GetSLOEntryHistory 见 sloview.Source
func (q *HistoryQuery) GetSLOEntryHistory(ctx context.Context, clusterID string) (*slo.EntryHistory, error) {
	if q.stored == nil {
		return nil, errNoLongHistory
	}
	return q.stored.EntryHistory(ctx, clusterID)
}
