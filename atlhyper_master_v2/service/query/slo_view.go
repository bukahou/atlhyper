package query

import (
	"context"

	"AtlHyper/atlhyper_master/services/serviceidentity"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master_v2/service/query/sloview"
	slomodel "AtlHyper/model_v3/slo"
)

// ProbeListReader 从外面打开各个网址的结果（probes.Service 满足）
type ProbeListReader = sloview.ProbeSource

// GetSLODomains SLO 入口列表（组装见 sloview；数据来自本门面的 OTel 与 SLO 两个小服务）
// envGroup 非空时只列这一组环境的（汇总也只算它们）
func (q *QueryService) GetSLODomains(ctx context.Context, clusterID, timeRange, envGroup string) (*model.SLODomainsResponseV2, error) {
	envs, err := q.entryEnvironments(clusterID, envGroup)
	if err != nil {
		return nil, err
	}
	return sloview.Domains(ctx, q, clusterID, timeRange, envs)
}

// GetSLOPage SLO 页：入口列表加上从外面打开的结果（见 sloview.Page）
func (q *QueryService) GetSLOPage(ctx context.Context, clusterID, timeRange, envGroup string) (*model.SLODomainsResponseV2, error) {
	envs, err := q.entryEnvironments(clusterID, envGroup)
	if err != nil {
		return nil, err
	}
	return sloview.Page(ctx, q, q.SLOQuery.probes, clusterID, timeRange, envs, func(ref string) string { return q.ServicePageRef(ctx, clusterID, ref) })
}

// entryEnvironments 每个入口属于哪一组环境：按它背后的服务认
func (q *QueryService) entryEnvironments(clusterID, only string) (sloview.Environments, error) {
	snap, err := q.K8sQuery.store.GetSnapshot(clusterID)
	if err != nil {
		return sloview.Environments{}, err
	}
	envs := serviceidentity.NewEnvIndex(serviceidentity.SeenIn(snap))
	return sloview.Environments{Only: only, Of: func(d model.DomainSLOResponseV2) string {
		for _, s := range d.Services {
			if g := envs.OfEntity(aiops.EntityKey(s.Namespace, "service", s.ServiceName)); s.Namespace != "" {
				return g
			}
		}
		return ""
	}}, nil
}

// GetSLODomainHistory SLO 入口的历史
func (q *QueryService) GetSLODomainHistory(ctx context.Context, clusterID, host, timeRange string) (*model.SLODomainHistoryResponse, error) {
	return sloview.History(ctx, q, clusterID, host, timeRange)
}

// GetSLODomainErrors 入口的 5xx 按时间的分布：背后的服务有没有链路数据按快照里的对应规则认（serviceresolve.Resolver.TracedService）
func (q *QueryService) GetSLODomainErrors(ctx context.Context, clusterID, host, timeRange string) (*model.SLODomainErrorsResponse, error) {
	return sloview.ErrorsOverTime(ctx, q, clusterID, host, timeRange, q.traceLookup(clusterID))
}

// GetSLODomainLatency 入口在查看窗口里的延迟、状态码分布与按后端拆开的 5xx
func (q *QueryService) GetSLODomainLatency(ctx context.Context, clusterID, host, timeRange string) (*model.LatencyDistributionResponse, error) {
	return sloview.Latency(ctx, q, clusterID, host, timeRange, func(ref string) string { return q.ServicePageRef(ctx, clusterID, ref) })
}

// SLODomainDistribution 一个入口在给的那份入口统计里合起来的分布（见 sloview.DomainDistribution）
func (q *QueryService) SLODomainDistribution(domain string, source, windowed, recent []slomodel.IngressSLO, mappings []*model.SLORouteMapping) model.LatencyDistributionResponse {
	return sloview.DomainDistribution(domain, source, windowed, recent, mappings)
}

// GetSLOSummary 各入口按目标窗口达标与否的汇总（与 SLO 页同一份）
func (q *QueryService) GetSLOSummary(ctx context.Context, clusterID string) (*model.SLOSummary, error) {
	return sloview.Summary(ctx, q, clusterID)
}
