package query

import (
	"context"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/service/query/sloview"
)

// GetSLODomains SLO 入口列表（组装见 sloview；数据来自本门面的 OTel 与 SLO 两个小服务）
func (q *QueryService) GetSLODomains(ctx context.Context, clusterID, timeRange string) (*model.SLODomainsResponseV2, error) {
	return sloview.Domains(ctx, q, clusterID, timeRange)
}

// GetSLODomainHistory SLO 入口的历史
func (q *QueryService) GetSLODomainHistory(ctx context.Context, clusterID, host, timeRange string) (*model.SLODomainHistoryResponse, error) {
	return sloview.History(ctx, q, clusterID, host, timeRange)
}

// GetSLODomainErrors 入口的 5xx 按时间的分布：背后的服务有没有链路数据按快照里的对应规则认（serviceresolve.Resolver.TracedService）
func (q *QueryService) GetSLODomainErrors(ctx context.Context, clusterID, host, timeRange string) (*model.SLODomainErrorsResponse, error) {
	return sloview.ErrorsOverTime(ctx, q, clusterID, host, timeRange, q.traceLookup(clusterID))
}

// GetSLOSummary 各入口按目标窗口达标与否的汇总（与 SLO 页同一份）
func (q *QueryService) GetSLOSummary(ctx context.Context, clusterID string) (*model.SLOSummary, error) {
	return sloview.Summary(ctx, q, clusterID)
}
