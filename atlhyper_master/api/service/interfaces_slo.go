package service

import (
	"context"

	"AtlHyper/atlhyper_master/shared/model"
	slomodel "AtlHyper/model_v3/slo"
)

// QuerySLOView SLO 入口页的组装（门面上组合 OTel 与 SLO 两个小服务）
type QuerySLOView interface {
	// GetSLODomains 入口列表；timeRange 须是 slomodel.ViewWindows 里的一档（网关校验）
	GetSLODomains(ctx context.Context, clusterID, timeRange, envGroup string) (*model.SLODomainsResponseV2, error)
	// GetSLOPage SLO 页：入口列表加上从外面打开各个网址的结果（只有探测、没有请求的也各占一行）
	GetSLOPage(ctx context.Context, clusterID, timeRange, envGroup string) (*model.SLODomainsResponseV2, error)
	GetSLODomainHistory(ctx context.Context, clusterID, host, timeRange string) (*model.SLODomainHistoryResponse, error)
	// GetSLODomainErrors 入口在查看窗口里的 5xx（与 4xx）按时间的分布（入口详情与 AI 的 query_slo 共用）
	GetSLODomainErrors(ctx context.Context, clusterID, host, timeRange string) (*model.SLODomainErrorsResponse, error)
	// GetSLODomainLatency 入口在查看窗口里的延迟、状态码分布与按后端拆开的 5xx（同上，两处共用）
	GetSLODomainLatency(ctx context.Context, clusterID, host, timeRange string) (*model.LatencyDistributionResponse, error)
	// SLODomainDistribution 一个入口在 source 那份入口统计里合起来的状态码分布与按后端拆开的 5xx：背后是哪些服务先从 mappings 认，
	// 没有映射时从 windowed（同一窗口的）、再从 recent（最近 5 分钟的）反查。AI 的 query_slo 拿快照里的统计问它
	SLODomainDistribution(domain string, source, windowed, recent []slomodel.IngressSLO, mappings []*model.SLORouteMapping) model.LatencyDistributionResponse
	// GetSLOSummary 各入口按自己的目标窗口达标与否的汇总（与 GetSLODomains 的 summary 同一份，不随查看窗口变）：总览、AI 工具取它
	GetSLOSummary(ctx context.Context, clusterID string) (*model.SLOSummary, error)
}
