// atlhyper_master_v2/gateway/handler/slo.go
// SLO API Handler — 共用结构体和辅助函数
//
// 各职责分布在:
//
//	slo_domains.go   — DomainsV2 / DomainDetail / DomainHistory（组装在 service/query/sloview）
//	slo_targets.go   — Targets
//	slo_latency.go   — LatencyDistribution
package slo

import (
	"context"

	"AtlHyper/atlhyper_master_v2/service"
	"AtlHyper/common/logger"
)

var sloLog = logger.Module("SLO-Handler")

// SLOHandler SLO API Handler
type SLOHandler struct {
	querySvc service.Query
	opsSvc   service.Ops
}

// NewSLOHandler 创建 SLOHandler
func NewSLOHandler(querySvc service.Query, opsSvc service.Ops) *SLOHandler {
	return &SLOHandler{
		querySvc: querySvc,
		opsSvc:   opsSvc,
	}
}

// defaultClusterID 获取默认集群 ID
func (h *SLOHandler) defaultClusterID(_ context.Context) string {
	agents, err := h.querySvc.ListClusters(context.Background())
	if err == nil && len(agents) > 0 {
		return agents[0].ClusterID
	}
	return "default"
}
