// packet_drops.go 丢包计数从哪来 —— 采集与查询两端的对齐点。换网络插件时在这里加一种来源，查询与主控不动。
//
// 现在只有 Cilium 的 Hubble（每台节点上 cilium 代理的 hubble-metrics 端口）：
//   - 采集端：采集器的抓取任务名是 PacketDropJob，只留 MetricPacketDrops，给每条带上节点名（PacketDropNode）
//   - 任务名会成为 service.name，⛔ 两边要一起改：按它认「这台节点抓没抓到」（抓取自带的 up）

package metricnames

import "AtlHyper/model_v3/metrics"

const (
	MetricPacketDrops = "hubble_drop_total"
	PacketDropJob     = "hubble-drop"
	PacketDropNode    = "node"
)

// PacketDropReasons Hubble 的原因 → 统一写法；没列的照原样给
var PacketDropReasons = map[string]string{
	"POLICY_DENIED":                           metrics.DropPolicyDenied,
	"POLICY_DENY":                             metrics.DropPolicyDenied,
	"AUTH_REQUIRED":                           metrics.DropPolicyDenied,
	"UNSUPPORTED_L2_PROTOCOL":                 metrics.DropUnsupported,
	"UNSUPPORTED_L3_PROTOCOL":                 metrics.DropUnsupported,
	"UNKNOWN_L4_PROTOCOL":                     metrics.DropUnsupported,
	"CT_UNKNOWN_L4_PROTOCOL":                  metrics.DropUnsupported,
	"UNSUPPORTED_PROTOCOL_FOR_NAT_MASQUERADE": metrics.DropUnsupported,
	"UNKNOWN_L3_TARGET_ADDRESS":               metrics.DropUnknownTarget,
	"STALE_OR_UNROUTABLE_IP":                  metrics.DropUnknownTarget,
	"NO_MATCHING_LOCAL_CONTAINER_FOUND":       metrics.DropUnknownTarget,
	"DROP_EP_NOT_READY":                       metrics.DropNotReady,
	"DROP_HOST_NOT_READY":                     metrics.DropHostNotReady,
	"SERVICE_BACKEND_NOT_FOUND":               metrics.DropNoBackend,
	"FIB_LOOKUP_FAILED":                       metrics.DropNoRoute,
	"NO_TUNNEL_OR_ENCAPSULATION_ENDPOINT":     metrics.DropNoRoute,
	"LOCAL_HOST_IS_UNREACHABLE":               metrics.DropNoRoute,
	"NO_EGRESS_GATEWAY":                       metrics.DropNoRoute,
	"NO_NODE_ID":                              metrics.DropNoRoute,
	"INVALID_SOURCE_MAC":                      metrics.DropBadPacket,
	"INVALID_DESTINATION_MAC":                 metrics.DropBadPacket,
	"INVALID_SOURCE_IP":                       metrics.DropBadPacket,
	"INVALID_PACKET_DROPPED":                  metrics.DropBadPacket,
	"CT_TRUNCATED_OR_INVALID_HEADER":          metrics.DropBadPacket,
	"CT_MISSING_TCP_ACK_FLAG":                 metrics.DropBadPacket,
	"CT_CANNOT_CREATE_ENTRY_FROM_PACKET":      metrics.DropConnTracking,
	"CT_MAP_INSERTION_FAILED":                 metrics.DropConnTracking,
	"UNKNOWN_CONNECTION_TRACKING_STATE":       metrics.DropConnTracking,
	"REACHED_EDT_RATE_LIMITING_DROP_HORIZON":  metrics.DropRateLimited,
	"DROP_RATE_LIMITED":                       metrics.DropRateLimited,
}

// PacketDropScrape 采集器那边要与查询对上的几处（安装包的测试核对）
func PacketDropScrape() (job, metric, nodeLabel string) {
	return PacketDropJob, MetricPacketDrops, PacketDropNode
}
