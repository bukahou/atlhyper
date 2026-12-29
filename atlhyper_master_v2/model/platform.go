package model

import "time"

// 集群底层判断用的线与时长（只此一份：判断、设置页的说明都取这里）
const (
	// 磁盘写入慢不慢看的平均耗时（刷写，没有时写入，见 DiskMeasure*）：过了 High 连续满 HighFor 开「高」，过了 Critical 连续满 CriticalFor 开「严重」。
	// 与硬件页给数字标色的 50 / 200 毫秒是两回事：那边只提醒看一眼，这边要叫人
	DiskWriteHighMs      = 100.0
	DiskWriteHighFor     = 2 * time.Minute
	DiskWriteCriticalMs  = 1000.0
	DiskWriteCriticalFor = time.Minute
	// DiskWriteMinPerMinute 一分钟不到这么多次的不判：几次的平均说明不了什么
	DiskWriteMinPerMinute = 10.0
	// DiskFastMs 平时比这快的才算快盘，按 High 那条线判；机械盘与没见过它平时多快的盘只看 Critical
	DiskFastMs = 10.0

	// 丢包「比平时多」：最近一段至少 DropNotableMin 个，又不少于平时（95 分位）的 DropNotableTimes 倍。
	// 平时至少看过 DropUsualMinWindows 段（一段 10 分钟，共 6 小时）才比
	DropNotableMin      = 20
	DropNotableTimes    = 3
	DropUsualMinWindows = 36

	// 各项的风险（决定严重度）
	PlatformRiskEvidence = 0.3 // 只作证据
	PlatformRiskMedium   = 0.5
	PlatformRiskHigh     = 0.7
	PlatformRiskCritical = 0.9
)

// 磁盘写入慢不慢看的是哪个数（PlatformRow 的参数 measure）
const (
	DiskMeasureFlush = "flush" // 刷写平均：把数据真正落盘要多久，最近 1 分钟
	DiskMeasureWrite = "write" // 写入平均，最近 5 分钟；没有刷写这个数、或这块盘刷得太少时看它
)

// PlatformRowKeys 「集群底层」四行（页面上的顺序）；etcd 那一行也可能是 PlatformRowDatastore
var PlatformRowKeys = []string{PlatformRowNodeNetwork, PlatformRowDiskWrite, PlatformRowEtcd, PlatformRowDNS}

const (
	PlatformRowNodeNetwork = "node_network"
	PlatformRowDiskWrite   = "disk_write"
	PlatformRowEtcd        = "etcd"
	// PlatformRowDatastore 与 etcd 是同一行：k3s 不用 etcd 时（cluster.UsesDatastore）叫集群数据库
	PlatformRowDatastore = "datastore"
	PlatformRowDNS       = "dns"
)

// 一行说的话（PlatformRow.Text.Code）；{} 里是参数
const (
	// 哪一行都可能用到的「不知道」
	PlatformUnknownNoSnapshot = "platform.unknown.no_snapshot" // {}：还没有快照
	PlatformUnknownOldAgent   = "platform.unknown.old_agent"   // {}：旧版 Agent 不报，要升级
	PlatformUnknownStarting   = "platform.unknown.starting"    // {}：Agent 刚启动，第一轮还没查完
	PlatformUnknownStale      = "platform.unknown.stale"       // {minutes}：很久没有新的检查结果
	PlatformUnknownPath       = "platform.unknown.path"        // {}：没答，但从 Agent 往外本来就不通，分不清是不是它的事

	PlatformNetworkOK              = "platform.network.ok"               // {nodes, from}
	PlatformNetworkPending         = "platform.network.pending"          // {node, from, rounds, need}：这几轮连不上，还没到算出事的轮数
	PlatformNetworkBroken          = "platform.network.broken"           // {node, from}
	PlatformNetworkBrokenMore      = "platform.network.broken_more"      // {node, from, count}：同上，不止一台
	PlatformNetworkIsolated        = "platform.network.isolated"         // {from}
	PlatformNetworkNodeUnreachable = "platform.network.node_unreachable" // {node, from}：整台都连不上
	PlatformNetworkNodeAway        = "platform.network.node_away"        // {node}：不就绪或刚回来，先不判它上面的 Pod
	PlatformNetworkNoTarget        = "platform.network.no_target"        // {node}
	PlatformNetworkNeverConnected  = "platform.network.never_connected"  // {node, since}：since 是 Agent 开始查的时刻
	PlatformNetworkOneNamespace    = "platform.network.one_namespace"    // {node}
	PlatformNetworkOneWorkload     = "platform.network.one_workload"     // {node}：能试的只有一个应用，它连不上了
	PlatformNetworkBlocked         = "platform.network.blocked"          // {from}：连自己那台上的都连不上
	PlatformNetworkUnclear         = "platform.network.unclear"          // {from}：别的每一台都不通，自己那台上没有能对照的
	PlatformNetworkUnknownSelf     = "platform.network.unknown_self"     // {node}：只有它通，Agent 认不出自己在哪台
	PlatformNetworkSingleNode      = "platform.network.single_node"      // {}：只有一台节点，不适用

	PlatformDiskOK       = "platform.disk.ok"        // {node, device, measure, ms}：最慢的那块
	PlatformDiskIdle     = "platform.disk.idle"      // {}：没有哪块盘写得够多
	PlatformDiskPending  = "platform.disk.pending"   // {node, device, measure, ms}：过线了，还没满规定的时长
	PlatformDiskSlow     = "platform.disk.slow"      // {node, device, measure, ms}
	PlatformDiskSlowMore = "platform.disk.slow_more" // {node, device, measure, ms, more}：另外还有几块
	PlatformDiskLost     = "platform.disk.lost"      // {node, device, measure}：刚才很慢，现在没有新的读数
	PlatformDiskPartial  = "platform.disk.partial"   // {node}：别的都正常，只有它没有磁盘指标
	PlatformDiskNoData   = "platform.disk.no_data"   // {}：没有节点指标

	PlatformEtcdOK             = "platform.etcd.ok"              // {ms, count}
	PlatformEtcdPending        = "platform.etcd.pending"         // {node, rounds, need}
	PlatformEtcdFailed         = "platform.etcd.failed"          // {node}
	PlatformEtcdSlow           = "platform.etcd.slow"            // {node, ms}
	PlatformEtcdAPIUnreachable = "platform.etcd.api_unreachable" // {node}
	PlatformEtcdAPIUnhealthy   = "platform.etcd.api_unhealthy"   // {node}
	PlatformEtcdMajority       = "platform.etcd.majority"        // {bad, total}
	PlatformEtcdNodeDown       = "platform.etcd.node_down"       // {node}：那台节点不就绪或刚回来
	PlatformEtcdNoEndpoints    = "platform.etcd.no_endpoints"    // {}
	PlatformEtcdForbidden      = "platform.etcd.forbidden"       // {}
	PlatformEtcdNeverAnswered  = "platform.etcd.never_answered"  // {since}

	// 同上，k3s 不用 etcd 的：参数相同，别的几句两种都用
	PlatformDatastoreOK           = "platform.datastore.ok"
	PlatformDatastorePending      = "platform.datastore.pending"
	PlatformDatastoreFailed       = "platform.datastore.failed"
	PlatformDatastoreSlow         = "platform.datastore.slow"
	PlatformDatastoreAPIUnhealthy = "platform.datastore.api_unhealthy"
	PlatformDatastoreMajority     = "platform.datastore.majority"
	PlatformDatastoreNodeDown     = "platform.datastore.node_down"

	PlatformDNSOK            = "platform.dns.ok"             // {ms, count}
	PlatformDNSPending       = "platform.dns.pending"        // {target, rounds, need}
	PlatformDNSOnePod        = "platform.dns.one_pod"        // {target, bad, total}
	PlatformDNSAll           = "platform.dns.all"            // {}
	PlatformDNSService       = "platform.dns.service"        // {}
	PlatformDNSSlow          = "platform.dns.slow"           // {target, ms}：答得出、但很慢
	PlatformDNSOnBadNode     = "platform.dns.on_bad_node"    // {target, node}
	PlatformDNSNoEndpoints   = "platform.dns.no_endpoints"   // {}
	PlatformDNSNoDomain      = "platform.dns.no_domain"      // {}
	PlatformDNSNeverAnswered = "platform.dns.never_answered" // {since}

	// 丢包（PlatformDrops.Lines）；reason 是 metrics.Drop*，认不出的是来源自己的写法
	PlatformDropsOK       = "platform.drops.ok"       // {}
	PlatformDropsMore     = "platform.drops.more"     // {node, reason, minutes, count, usual}
	PlatformDropsNew      = "platform.drops.new"      // {node, reason, minutes, count}：平时几乎没有这种
	PlatformDropsLearning = "platform.drops.learning" // {}：刚开始采集，还不知道平时多少
	PlatformDropsPartial  = "platform.drops.partial"  // {node}：只有它没有数据
	PlatformDropsNoData   = "platform.drops.no_data"  // {}：采集过，现在没有新的
)

// PlatformCodes 全部说法代码（核对规格用）
func PlatformCodes() []string {
	return []string{
		PlatformUnknownNoSnapshot, PlatformUnknownOldAgent, PlatformUnknownStarting, PlatformUnknownStale, PlatformUnknownPath,
		PlatformNetworkOK, PlatformNetworkPending, PlatformNetworkBroken, PlatformNetworkBrokenMore, PlatformNetworkIsolated, PlatformNetworkNodeUnreachable, PlatformNetworkNodeAway,
		PlatformNetworkNoTarget, PlatformNetworkNeverConnected, PlatformNetworkOneNamespace, PlatformNetworkOneWorkload, PlatformNetworkBlocked, PlatformNetworkUnclear, PlatformNetworkUnknownSelf, PlatformNetworkSingleNode,
		PlatformDiskOK, PlatformDiskIdle, PlatformDiskPending, PlatformDiskSlow, PlatformDiskSlowMore, PlatformDiskLost, PlatformDiskPartial, PlatformDiskNoData,
		PlatformEtcdOK, PlatformEtcdPending, PlatformEtcdFailed, PlatformEtcdSlow, PlatformEtcdAPIUnreachable, PlatformEtcdAPIUnhealthy,
		PlatformEtcdMajority, PlatformEtcdNodeDown, PlatformEtcdNoEndpoints, PlatformEtcdForbidden, PlatformEtcdNeverAnswered,
		PlatformDatastoreOK, PlatformDatastorePending, PlatformDatastoreFailed, PlatformDatastoreSlow, PlatformDatastoreAPIUnhealthy, PlatformDatastoreMajority, PlatformDatastoreNodeDown,
		PlatformDNSOK, PlatformDNSPending, PlatformDNSOnePod, PlatformDNSAll, PlatformDNSService, PlatformDNSSlow, PlatformDNSOnBadNode,
		PlatformDNSNoEndpoints, PlatformDNSNoDomain, PlatformDNSNeverAnswered,
		PlatformDropsOK, PlatformDropsMore, PlatformDropsNew, PlatformDropsLearning, PlatformDropsPartial, PlatformDropsNoData,
	}
}

// PlatformRow 「集群底层」的一行：状态与一句话（代码 + 参数，句子模板在前端）
type PlatformRow struct {
	Key  string `json:"key"`
	Tone Tone   `json:"tone"` // ok / warn / crit / unknown（Tone*）
	Text Phrase `json:"text"`
	// Subject 这一行说的是哪个对象（实体键）；不是出事时为空
	Subject string `json:"subject"`
	// IncidentID 这个对象进行中的事件；没有为空
	IncidentID string `json:"incidentId"`
}

// PlatformDrops 各节点的网络层丢的包，和平时比。只作证据：不开事件、不发通知、不进总的状态
type PlatformDrops struct {
	Tone Tone `json:"tone"` // ok / warn（有比平时多的）/ unknown
	// Lines 比平时多的一处一句（最多几句，多得厉害的在前）；没有时是一句总的
	Lines []Phrase `json:"lines"`
	// Items 各节点各原因最近丢了几个（比平时多的在前，与 Lines 同一个顺序）：给 AI 看，页面不用
	Items []PlatformDropItem `json:"-"`
}

// PlatformDropItem 一台节点上的一种原因
type PlatformDropItem struct {
	Node, Reason string
	Raw          []string // 来源自己的写法，多的在前
	Protocols    []string
	Count        int64  // 最近一段（10 分钟）
	Usual        *int64 // 平时一段里多在这么多以内；nil = 还不知道
	More         bool   // 比平时多
}

// PlatformHealth GET /api/v2/observe/platform 的响应：从 Agent 那台看，集群底层正不正常
type PlatformHealth struct {
	// CheckedAt 最近一轮检查的时刻（RFC 3339，UTC）；没有为 null
	CheckedAt *string `json:"checkedAt"`
	FromNode  string  `json:"fromNode"` // Agent 在哪台；不知道为空
	// Tone 四行里最重的（crit > warn > unknown > ok）：都是 ok 时页面收成一行
	Tone Tone          `json:"tone"`
	Rows []PlatformRow `json:"rows"`
	// Drops 丢包；没有采集这一项（网络插件不是 Cilium、采集器没抓、旧版 Agent）时为 null
	Drops *PlatformDrops `json:"drops"`
}
