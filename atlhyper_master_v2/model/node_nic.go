package model

import "time"

// NICState 一块物理网卡最近一段时间断过没有
type NICState string

const (
	NICDown     NICState = "down"     // 断开后还没连回来
	NICDropped  NICState = "dropped"  // 断过，现在连着
	NICSteady   NICState = "steady"   // 没断过
	NICUnlinked NICState = "unlinked" // 整段时间都没连上（没在用的网卡）
	NICUnknown  NICState = "unknown"  // 没有数据：⛔ 不当成没断过
)

// NodeNICView 节点的网卡最近断过没有：节点表的「网卡」一列、节点页网络那一块、AI 的节点工具同一份
type NodeNICView struct {
	// State 各网卡里最要紧的一种（没在用的网卡不算；全都没连上时为 unlinked）
	State NICState `json:"state"`
	Tone  Tone     `json:"tone"`
	// WindowHours 看最近多少小时；没有数据时为 0
	WindowHours int `json:"windowHours"`
	// Drops 各网卡断开的次数合计
	Drops int `json:"drops"`
	// NICs 各物理网卡（虚拟接口不列）：在用的在前，再按名字
	NICs []NICView `json:"nics"`
}

// NICView 一块物理网卡
type NICView struct {
	Name  string   `json:"name"`
	State NICState `json:"state"`
	Drops int      `json:"drops"`
	// LastDropAt 最近一次断开的时刻（断着时就是从什么时候起断的）；没断过、不知道为 null
	LastDropAt *time.Time `json:"lastDropAt"`
	// LastDropBefore 断着时采不到这台节点，时刻只知道在 LastDropAt 与它之间；够准时为 null
	LastDropBefore *time.Time `json:"lastDropBefore"`
	// CountedFrom 数据盖不住整段时，从什么时候起有数（更早的不知道）；盖得住为 null
	CountedFrom *time.Time `json:"countedFrom"`
}
