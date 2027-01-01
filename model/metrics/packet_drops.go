package metrics

import "time"

// 丢包原因的统一写法；认不出的原因照来源自己的写法给
const (
	DropPolicyDenied  = "policy_denied"        // 被网络策略拒绝
	DropUnsupported   = "unsupported_protocol" // 协议不支持
	DropUnknownTarget = "unknown_target"       // 地址找不到
	DropNotReady      = "endpoint_not_ready"   // 目的 Pod 还没起来
	DropHostNotReady  = "host_not_ready"       // 节点的网络还没准备好
	DropNoBackend     = "no_backend"           // Service 后面没有能接的 Pod
	DropNoRoute       = "no_route"             // 找不到送过去的路
	DropBadPacket     = "bad_packet"           // 包本身不完整或不合法
	DropConnTracking  = "conn_tracking"        // 连接记录写不进去或对不上
	DropRateLimited   = "rate_limited"         // 超过限速
)

// PacketDrops 各节点的网络层最近丢了多少包、为什么。按节点数，说不出是谁发给谁的；平时也一直有一些，要和平时比着看
type PacketDrops struct {
	CheckedAt     time.Time   `json:"checkedAt"`
	WindowSeconds int64       `json:"windowSeconds"` // 「最近」是多长一段
	Nodes         []NodeDrops `json:"nodes"`         // 按名字排；空 = 这个集群没有采集这一项
}

// NodeDrops 一台节点
type NodeDrops struct {
	Node string `json:"node"`
	// Known 最近抓到过这台；假 = 不知道丢没丢
	Known bool `json:"known"`
	// UsualWindows 算平时用了几段（每段与 WindowSeconds 一样长）；太少时 Usual 还说明不了平时
	UsualWindows int          `json:"usualWindows"`
	Reasons      []DropReason `json:"reasons"` // 最近丢过的，多的在前
}

// DropReason 一种原因
type DropReason struct {
	Reason    string   `json:"reason"`
	Raw       []string `json:"raw,omitempty"` // 来源自己的写法，多的在前（几种合成一种时有几个）；旧版 Agent 不给
	Protocols []string `json:"protocols"`     // 最近丢的是哪几种协议，多的在前
	Count     int64    `json:"count"`         // 最近这一段丢了几个
	Usual     int64    `json:"usual"`         // 平时一段里多在这么多以内（95 分位）
}
