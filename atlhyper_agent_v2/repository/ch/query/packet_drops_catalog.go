// packet_drops_catalog.go 丢包计数从哪来 —— 采集与查询两端的对齐点。换网络插件时在这里加一种来源，查询与主控不动。
//
// 现在只有 Cilium 的 Hubble（每台节点上 cilium 代理的 hubble-metrics 端口）：
//   - 采集端：采集器的抓取任务 packetDropJob，只留 metricPacketDrops，给每条带上节点名（packetDropNode）
//   - 任务名会成为 service.name，⛔ 两边要一起改：按它认「这台节点抓没抓到」（抓取自带的 up）
package query

import "AtlHyper/model_v3/metrics"

const (
	metricPacketDrops = "hubble_drop_total"
	packetDropJob     = "hubble-drop"
	packetDropNode    = "node"
)

// packetDropReasons Hubble 的原因 → 统一写法；没列的照原样给
var packetDropReasons = map[string]string{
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
}

// PacketDropScrape 采集器那边要与查询对上的几处（安装包的测试核对）
func PacketDropScrape() (job, metric, nodeLabel string) {
	return packetDropJob, metricPacketDrops, packetDropNode
}
