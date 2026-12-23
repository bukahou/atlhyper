package metrics

import "time"

// 丢包原因的统一写法；认不出的原因照来源自己的写法给
const (
	DropPolicyDenied  = "policy_denied"        // 被网络策略拒绝
	DropUnsupported   = "unsupported_protocol" // 协议不支持
	DropUnknownTarget = "unknown_target"       // 地址找不到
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
	Protocols []string `json:"protocols"` // 最近丢的是哪几种协议，多的在前
	Count     int64    `json:"count"`     // 最近这一段丢了几个
	Usual     int64    `json:"usual"`     // 平时一段里多在这么多以内（95 分位）
}
