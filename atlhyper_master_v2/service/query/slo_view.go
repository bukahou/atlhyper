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

// GetSLODomainDetail 单个 SLO 入口
func (q *QueryService) GetSLODomainDetail(ctx context.Context, clusterID, host, timeRange string) (*model.DomainSLO, error) {
	return sloview.Detail(ctx, q, clusterID, host, timeRange)
}

// GetSLODomainHistory SLO 入口的历史
func (q *QueryService) GetSLODomainHistory(ctx context.Context, clusterID, host, timeRange string) (*model.SLODomainHistoryResponse, error) {
	return sloview.History(ctx, q, clusterID, host, timeRange)
}
