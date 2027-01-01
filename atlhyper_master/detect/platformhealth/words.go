package platformhealth

import (
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

// rowWords 每个说法代码写成话（给模型读；页面的中文是同一份，见 ui-platform-zh.ts，测试核对）
var rowWords = map[string]string{
	"platform.unknown.no_snapshot":      "还没有收到这个集群的快照",
	"platform.unknown.old_agent":        "这个集群的 Station 或 v3 的 Agent 版本较旧，不查这一项，升级之后才有",
	"platform.unknown.starting":         "Station 刚启动，第一轮还没查完",
	"platform.unknown.stale":            "已经 {minutes} 分钟没有新的检查结果",
	"platform.unknown.path":             "没答；但从 Station 往外本来就不通（见「节点之间」），分不清是不是它的事",
	"platform.network.ok":               "{nodes} 台节点上的 Pod 都连得上",
	"platform.network.pending":          "从 {from} 连不上 {node} 上的 Pod，已经 {rounds} 轮，满 {need} 轮算出事",
	"platform.network.broken":           "从 {from} 连不上 {node} 上的 Pod，节点本身是通的",
	"platform.network.broken_more":      "从 {from} 连不上 {node} 等 {count} 台节点上的 Pod，节点本身是通的",
	"platform.network.isolated":         "{from} 和其他节点之间不通（Station 在这台上）",
	"platform.network.node_unreachable": "从 {from} 连不上 {node}，整台都不通",
	"platform.network.node_away":        "{node} 不就绪或刚回来，先不判它上面的 Pod",
	"platform.network.no_target":        "{node} 上没有能拿来试连的 Pod",
	"platform.network.never_connected":  "{node}：从 {since} Station 启动起，一次都没连上过它上面的 Pod；可能是网络策略不让连，也可能一直坏着",
	"platform.network.one_namespace":    "{node}：连不上的 Pod 都在同一个命名空间，可能是网络策略",
	"platform.network.one_workload":     "{node}：能拿来试连的只有一个应用，它连不上了；可能是它自己或它的网络策略，不一定是节点",
	"platform.network.blocked":          "从 {from} 哪台上的 Pod 都连不上，连自己这台上的也是，多半是网络策略不让 Station 连",
	"platform.network.unclear":          "从 {from} 连不上别的每一台，它自己这台上又没有能对照的 Pod：分不清是它和别人之间不通，还是网络策略不让 Station 连",
	"platform.network.unknown_self":     "只有 {node} 连得上，别的都不通；Station 认不出自己在哪台，分不清是那几台坏了，还是 Station 那台和它们之间不通",
	"platform.network.single_node":      "只有一台节点，没有别的可连",
	"platform.disk.ok":                  "最慢的是 {node} 的 {device}，{measure}平均 {ms}",
	"platform.disk.idle":                "各台的盘都没怎么写",
	"platform.disk.pending":             "{node} 的 {device} {measure}平均要 {ms}，再看一会儿",
	"platform.disk.slow":                "{node} 的 {device} {measure}平均要 {ms}",
	"platform.disk.slow_more":           "{node} 的 {device} {measure}平均要 {ms}，另外还有 {more} 块盘也慢",
	"platform.disk.lost":                "{node} 的 {device} 刚才{measure}很慢，现在没有新的读数（指标断了，或几乎一次都写不成）：不当成好了",
	"platform.disk.partial":             "{node} 没有磁盘指标；别的节点都正常",
	"platform.disk.no_data":             "没有节点指标",
	"platform.etcd.ok":                  "{count} 个 API server 的 etcd 都答得上，最慢 {ms}",
	"platform.etcd.pending":             "{node} 的 etcd 不正常，已经 {rounds} 轮，满 {need} 轮算出事",
	"platform.etcd.failed":              "{node} 上的 API server 说 etcd 没答",
	"platform.etcd.slow":                "{node} 上的 etcd 答得很慢：{ms}",
	"platform.etcd.api_unreachable":     "{node} 上的 API server 连不上",
	"platform.etcd.api_unhealthy":       "{node} 上的 API server 说自己不正常，不是 etcd 的事",
	"platform.etcd.majority":            "{total} 个 API server 里有 {bad} 个不正常（连不上，或它的 etcd 不正常）",
	"platform.etcd.node_down":           "{node} 不就绪或刚回来，它上面的 etcd 先不判",
	"platform.etcd.no_endpoints":        "找不到 API server 的地址",
	"platform.etcd.forbidden":           "Station 没有权限问 API server 的健康状态",
	"platform.datastore.ok":             "{count} 个 API server 的集群数据库都答得上，最慢 {ms}",
	"platform.datastore.pending":        "{node} 的集群数据库不正常，已经 {rounds} 轮，满 {need} 轮算出事",
	"platform.datastore.failed":         "{node} 上的 API server 说集群数据库没答",
	"platform.datastore.slow":           "{node} 上的集群数据库答得很慢：{ms}",
	"platform.datastore.api_unhealthy":  "{node} 上的 API server 说自己不正常，不是集群数据库的事",
	"platform.datastore.majority":       "{total} 个 API server 里有 {bad} 个不正常（连不上，或它的集群数据库不正常）",
	"platform.datastore.node_down":      "{node} 不就绪或刚回来，它上面的集群数据库先不判",
	"platform.etcd.never_answered":      "从 {since} Station 启动起，API server 一次都没答过",
	"platform.dns.ok":                   "{count} 个 DNS 的 Pod 都答得上，最慢 {ms}",
	"platform.dns.pending":              "{target} 答不上来或很慢，已经 {rounds} 轮，满 {need} 轮算出事",
	"platform.dns.one_pod":              "{total} 个 DNS 的 Pod 里有 {bad} 个答不上来（{target}）：一部分查询可能会慢",
	"platform.dns.all":                  "集群 DNS 全都答不上来：按名字找不到集群里的服务",
	"platform.dns.service":              "每个 DNS 的 Pod 都答，走 Service 地址不答",
	"platform.dns.slow":                 "DNS 答得很慢（{target}）：最近一次 {ms}",
	"platform.dns.on_bad_node":          "{target} 不答，它在出事的 {node} 上",
	"platform.dns.no_endpoints":         "找不到集群的 DNS",
	"platform.dns.no_domain":            "认不出集群域名",
	"platform.dns.never_answered":       "从 {since} Station 启动起，DNS 一次都没答过",
	"platform.drops.ok":                 "各台丢的包和平时差不多",
	"platform.drops.more":               "{node} 丢包比平时多：{reason}，最近 {minutes} 分钟 {count} 个，平时多在 {usual} 个以内",
	"platform.drops.new":                "{node} 开始丢包：{reason}，最近 {minutes} 分钟 {count} 个，平时几乎没有",
	"platform.drops.learning":           "刚开始采集，还不知道平时丢多少",
	"platform.drops.partial":            "{node} 没有丢包的数据；别的和平时差不多",
	"platform.drops.no_data":            "没有新的丢包数据",
}

// rowNames 四行的叫法
var rowNames = map[string]string{
	model.PlatformRowNodeNetwork: "节点之间",
	model.PlatformRowDiskWrite:   "磁盘写入",
	model.PlatformRowEtcd:        "etcd",
	model.PlatformRowDatastore:   "集群数据库",
	model.PlatformRowDNS:         "集群 DNS",
}

// 参数为空时的叫法：API server 对不上节点、Agent 不知道自己在哪台
const (
	unnamedNode = "控制面"
	unnamedFrom = "Station 那台"
)

// measureWords 磁盘看的是哪个数
var measureWords = map[string]string{model.DiskMeasureFlush: "刷写", model.DiskMeasureWrite: "写入"}

// dropOther 没有统一写法的原因：说「别的原因」，来源自己的写法另给（页面放在悬停里）
const dropOther = "other"

// dropReasonWords 丢包的原因
var dropReasonWords = map[string]string{
	metrics.DropPolicyDenied: "被网络策略拒绝", metrics.DropUnsupported: "协议不支持", metrics.DropUnknownTarget: "地址找不到",
	metrics.DropNotReady: "目的 Pod 还没起来", metrics.DropHostNotReady: "节点的网络还没准备好", metrics.DropNoBackend: "Service 后面没有能接的 Pod",
	metrics.DropNoRoute: "找不到送过去的路", metrics.DropBadPacket: "包不完整或不合法", metrics.DropConnTracking: "连接记录写不进去",
	metrics.DropRateLimited: "超过限速", dropOther: "别的原因",
}

// DropReasonText 丢包的原因写成话
func DropReasonText(reason string) string { return dropReasonWords[knownDropReason(reason)] }

func knownDropReason(reason string) string {
	if dropReasonWords[reason] == "" {
		return dropOther
	}
	return reason
}

// rawDropReasons 来源自己的写法；旧版 Agent 不另给，认不出的那种原因本身就是
func rawDropReasons(r metrics.DropReason) []string {
	if len(r.Raw) == 0 && knownDropReason(r.Reason) == dropOther {
		return []string{r.Reason}
	}
	return r.Raw
}

// toneWords 状态的叫法（与页面相同）
var toneWords = map[model.Tone]string{model.ToneOK: "正常", model.ToneWarn: "留意", model.ToneCrit: "出事", model.ToneUnknown: "不知道"}

// ToneText 状态写成话
func ToneText(tone model.Tone) string { return toneWords[tone] }

// RowName 这一行叫什么
func RowName(key string) string { return rowNames[key] }

// RowText 一行写成话；时刻写成 zone 时区的
func RowText(row model.PlatformRow, zone *time.Location) string { return PhraseText(row.Text, zone) }

// PhraseText 一句话（各行与丢包共用）
func PhraseText(phrase model.Phrase, zone *time.Location) string {
	text := rowWords[phrase.Code]
	for name, value := range phrase.Params {
		text = strings.ReplaceAll(text, "{"+name+"}", paramText(name, value, zone))
	}
	return text
}

func paramText(name string, value any, zone *time.Location) string {
	switch v := value.(type) {
	case float64:
		return msText(v)
	case string:
		switch {
		case name == "node" && v == "":
			return unnamedNode
		case name == "from" && v == "":
			return unnamedFrom
		case name == "measure":
			return measureWords[v]
		case name == "reason":
			return DropReasonText(v)
		case name == "since":
			if at, err := time.Parse(time.RFC3339, v); err == nil {
				return at.In(zone).Format("01-02 15:04")
			}
		}
		return v
	}
	return fmt.Sprint(value)
}
