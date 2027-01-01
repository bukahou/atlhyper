// atlhyper_master_v2/gateway/handler/slo.go
// SLO API Handler — 共用结构体和辅助函数
//
// 各职责分布在:
//
//	slo_domains.go   — DomainsV2 / DomainDetail / DomainHistory（组装在 service/query/sloview）
//	slo_targets.go   — UpdateTarget（目标写入与校验）
//	slo_latency.go   — LatencyDistribution
package slo

import (
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/service"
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

// requireCluster 请求里的 cluster_id；没给时已写出 400（⛔ 不回落到「第一个集群」：多集群时它是随机的，写操作会落错集群）
func requireCluster(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.URL.Query().Get("cluster_id")
	if id == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "cluster_id is required")
		return "", false
	}
	return id, true
}
