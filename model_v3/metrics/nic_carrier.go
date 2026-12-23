package metrics

import (
	"regexp"
	"time"
)

// NetworkCarrier 一块物理网卡最近一段时间里断过几次。由 Agent 按内核的载波变化计数（node_network_carrier_changes_total，
// 断开、连回各加 1，开机清零）的增量算：刚开机连上时就有 1–2，所以看的是增加了多少，不是数本身。
// NodeNetwork.Carrier 为 nil 表示不知道（没采这个计数、查询失败、旧版 Agent），⛔ 不当成 0 次
type NetworkCarrier struct {
	// WindowSeconds 看多长一段（到现在为止）
	WindowSeconds int64 `json:"windowSeconds"`
	// From 实际从什么时候起有数：晚于这一段的起点时，更早的不知道
	From time.Time `json:"from"`
	// Drops 这一段里断开过几次（一直没断过为 0；断开还没连回来的也算一次）
	Drops int `json:"drops"`
	// DownSince 断开后还没连回来：从什么时候起；连着、或这一段之前就没连着时为 nil
	DownSince *time.Time `json:"downSince,omitempty"`
	// Recent 最近的几次，新的在后，最多 MaxCarrierDrops 条
	Recent []CarrierDrop `json:"recent,omitempty"`
}

// CarrierDrop 相邻两次采样之间断开过：真正断开的时刻在 After 与 At 之间
type CarrierDrop struct {
	// At 第一次看到计数增加的那次采样
	At time.Time `json:"at"`
	// After 它前一次采样
	After time.Time `json:"after"`
	// Times 这两次采样之间断开几次
	Times int `json:"times"`
}

// MaxCarrierDrops 快照里一块网卡最多带多少条断开记录（次数不受它限制）
const MaxCarrierDrops = 50

// Time 断开的时刻：两次采样挨着时是第一次看到的那次；隔得久时是这一段的起点（多半就是这次断开让这台节点采不到的）
func (d CarrierDrop) Time() time.Time {
	if d.Loose() {
		return d.After
	}
	return d.At
}

// Loose 前后两次采样隔得久（主网卡断着时采不到这台节点）：断开的时刻只知道在这一段里
func (d CarrierDrop) Loose() bool { return d.At.Sub(d.After) > carrierLooseGap }

// carrierLooseGap 前后两次采样隔多久以上，断开的时刻写成一段而不是一个时刻（采样每 15 秒一次）
const carrierLooseGap = 90 * time.Second

// PartialFrom 数据盖不住 now 之前的整段时：从什么时候起有数（更早的不知道）；盖得住为 nil
func (c *NetworkCarrier) PartialFrom(now time.Time) *time.Time {
	if c == nil || !c.From.After(now.Add(-time.Duration(c.WindowSeconds)*time.Second).Add(carrierPartialSlack)) {
		return nil
	}
	from := c.From
	return &from
}

// carrierPartialSlack 第一次采样比起点晚这么久以内算盖住了整段
const carrierPartialSlack = 10 * time.Minute

// LastDrop 最近一次断开；没断过为 nil
func (c *NetworkCarrier) LastDrop() *CarrierDrop {
	if c == nil || len(c.Recent) == 0 {
		return nil
	}
	return &c.Recent[len(c.Recent)-1]
}

// DropsWithin 与 [from, to] 有交集的断开记录（按时间先后）
func (c *NetworkCarrier) DropsWithin(from, to time.Time) []CarrierDrop {
	if c == nil {
		return nil
	}
	var out []CarrierDrop
	for _, d := range c.Recent {
		if !d.At.Before(from) && !d.After.After(to) {
			out = append(out, d)
		}
	}
	return out
}

// VirtualNICPattern 容器网络、网桥、隧道、VLAN 子接口这些虚拟接口：它们随 Pod 与网络插件起落，不是网卡断线。
// 采集侧通常已经丢掉，没丢的按它排除（RE2 写法，Agent 的 SQL 与这里同一份）
const VirtualNICPattern = `^(lo|lxc|veth|cilium|cali|cni|flannel|tun|tap|vxlan|genev|gre|sit|ip6|ipip|docker|br-|br[0-9]|virbr|vnet|ovs|podman|nerdctl|kube|nodelocaldns|dummy|ifb|wg|tailscale|zt|bond|team|macvlan|ipvlan|weave|antrea)|[.@]`

var virtualNIC = regexp.MustCompile(VirtualNICPattern)

// PhysicalNIC 是不是物理网卡（按接口名：node-exporter 的载波计数不带接口种类）
func PhysicalNIC(name string) bool { return name != "" && !virtualNIC.MatchString(name) }
