package aiops

import (
	"maps"
	"sync"

	"AtlHyper/common/logger"
)

// 「什么问题」的写法：信号类型 + 原因码。给人的（通知标题与升级那句、检测写下的 Detail）经 ReasonWords，
// 给模型的（检测写下的 ModelDetail、工具结果里的原因码）经 ReasonForModel；两种写法出自下面同一组码表。
// 页面上的同一组叫法在前端的语言文件里（容器原因：atlhyper_web/src/i18n/locales/pod-reasons.ts），中文逐条相同由测试核对。
// 没登记的原因码写成「其他原因」并留日志，⛔ 不把原码直接写给人看

var reasonLog = logger.Module("AIOps-Reason")

// otherReason 没登记的原因码的说法
const otherReason = "其他原因"

// signalLabel 证据信号类型的叫法
var signalLabel = map[string]string{
	SignalContainerCrash:      "容器异常",
	SignalWorkloadUnavailable: "工作负载不可用",
	SignalK8sEvent:            "K8s 事件",
	SignalRestarts:            "重启次数异常",
	SignalNotReady:            "容器未就绪",
	SignalResource:            "资源使用异常",
	SignalNodePressure:        "节点压力",
	SignalAPMErrors:           "链路错误率升高",
	SignalAPMLatency:          "链路延迟升高",
	SignalLogErrors:           "错误日志激增",
	SignalRequestDrop:         "请求比平时少很多",
	SignalAlertCondition:      "告警条件",
	SignalRuntime:             "运行时异常",
	SignalJobFailed:           "Job 失败",
	SignalRolloutStuck:        "发布卡住",
	SignalNodeDown:            "节点不就绪 / 重启",
	SignalPodNetwork:          "Pod 网络不通",
	SignalDiskSlow:            "磁盘写入很慢",
	SignalEtcd:                "etcd 不正常",
	SignalClusterDNS:          "集群 DNS 不正常",
	SignalOther:               "其他指标异常",
}

// containerReasonLabel 容器 / Pod 的原因（K8s 的原因与检测自己的 RecentCrash / NotReady）：容器异常、容器未就绪、Job 失败里各容器的结束原因
var containerReasonLabel = map[string]string{
	"CrashLoopBackOff":           "反复被终止",
	"OOMKilled":                  "内存超限被终止",
	"ImagePullBackOff":           "拉不到镜像",
	"ErrImagePull":               "拉不到镜像",
	"InvalidImageName":           "镜像名不对",
	"CreateContainerConfigError": "配置有误",
	"CreateContainerError":       "容器建不起来",
	"RunContainerError":          "容器起不来",
	"ContainerCannotRun":         "容器起不来",
	"StartError":                 "启动出错",
	"ContainerCreating":          "正在创建",
	"PodInitializing":            "正在初始化",
	"Error":                      "出错退出",
	"Completed":                  "正常结束",
	"DeadlineExceeded":           "超过时限被终止",
	"Evicted":                    "被驱逐",
	"ContainerStatusUnknown":     "状态不明",
	ReasonPodTerminating:         "Pod 正在被删除",
	"RecentCrash":                "刚崩溃过，已重启",
	"NotReady":                   "没就绪",
}

// ContainerReasonWords 容器原因 → 说法的整张表（副本；核对页面的同一份用）
func ContainerReasonWords() map[string]string { return maps.Clone(containerReasonLabel) }

// jobFailureReasonLabel Job 失败的 K8s 原因
var jobFailureReasonLabel = map[string]string{
	"BackoffLimitExceeded":     "重试次数用完",
	"DeadlineExceeded":         "超过运行期限",
	"PodFailurePolicy":         "按失败策略判为失败",
	"MaxFailedIndexesExceeded": "失败的分片超过上限",
}

// nodeDownReasonLabel 节点不就绪或重启的原因码（aiops/nodedown 的 Reason*）
var nodeDownReasonLabel = map[string]string{"not_ready": "不就绪", "rebooted": "重启过"}

// platformReasonLabel 集群底层各项的原因码（Platform*）
var platformReasonLabel = map[string]string{
	PlatformPodsUnreachable: "节点本身是通的，上面的 Pod 连不上",
	PlatformNodeIsolated:    "和其他节点之间不通",
	PlatformWriteSlow:       "写入变慢",
	PlatformWriteStalled:    "写入几乎卡住",
	PlatformEtcdFailed:      "没答",
	PlatformEtcdSlow:        "答得很慢",
	PlatformAPIUnreachable:  "API server 连不上",
	PlatformAPIUnhealthy:    "API server 不正常，不是 etcd",
	PlatformDNSOnePod:       "有的 Pod 答不上来",
	PlatformDNSAll:          "全都答不上来",
	PlatformDNSSlow:         "答得很慢",
	PlatformDNSService:      "Service 地址不答",
	PlatformDNSOnBadNode:    "不答的 Pod 在这台节点上",
	PlatformAPIBeyondBreak:  "别的节点上的 API server 也连不上",
}

// rolloutReasonLabel 发布卡住时新版本停在哪一步
var rolloutReasonLabel = map[string]string{
	RolloutImagePull:     "拉不到镜像",
	RolloutCrashing:      "起来就退出",
	RolloutCannotStart:   "建不起来",
	RolloutUnschedulable: "新的 Pod 排不上节点",
	RolloutNotReady:      "在运行，就绪检查一直没过",
	RolloutNoPods:        "建不出新的 Pod",
	RolloutStarting:      "还没起来",
}

// usualReasonLabel 「持续变差」的原因码
var usualReasonLabel = map[string]string{
	ReasonAboveUsual:  "比平时高很多，一直没降",
	ReasonNoRequests:  "一个请求都没有",
	ReasonFewRequests: "只剩一小部分",
}

// ProblemLabel 一个问题（信号类型 + 原因码）写成话，如「容器异常（内存超限被终止）」；原因码经 ReasonWords
func ProblemLabel(signal, reason string) string {
	label, ok := signalLabel[signal]
	if !ok {
		label = signalLabel[SignalOther]
	}
	if reason == "" {
		return label
	}
	return label + "（" + ReasonWords(signal, reason) + "）"
}

// ownContainerReasons 容器原因里 AtlHyper 自己的码（检测自己的判断、kubectl 状态一列的叫法；K8s 的 reason 字段里没有这些名字）。
// 表里其余的是 K8s 自己的原因名
var ownContainerReasons = map[string]bool{"RecentCrash": true, "NotReady": true, ReasonPodTerminating: true}

// reasonTable 一个信号的码表：原因码 → 说法，以及哪些码是 AtlHyper 自己的（其余是 K8s 自己的原因名）
type reasonTable struct {
	words map[string]string
	own   func(code string) bool
}

func ownCodeIn(set map[string]bool) func(string) bool {
	return func(code string) bool { return set[code] }
}
func noOwnCode(string) bool  { return false }
func allOwnCode(string) bool { return true }

// reasonTables 有固定码表的信号
var reasonTables = map[string]reasonTable{
	SignalContainerCrash: {containerReasonLabel, ownCodeIn(ownContainerReasons)},
	SignalNotReady:       {containerReasonLabel, ownCodeIn(ownContainerReasons)},
	SignalJobFailed:      {jobFailureReasonLabel, noOwnCode},
	SignalNodeDown:       {nodeDownReasonLabel, allOwnCode}, // aiops/nodedown 的 Reason*
	SignalRolloutStuck:   {rolloutReasonLabel, allOwnCode},
	SignalPodNetwork:     {platformReasonLabel, allOwnCode},
	SignalDiskSlow:       {platformReasonLabel, allOwnCode},
	SignalEtcd:           {platformReasonLabel, allOwnCode},
	SignalClusterDNS:     {platformReasonLabel, allOwnCode},
	SignalAPMErrors:      {usualReasonLabel, allOwnCode},
	SignalAPMLatency:     {usualReasonLabel, allOwnCode},
	SignalLogErrors:      {usualReasonLabel, allOwnCode},
	SignalRequestDrop:    {usualReasonLabel, allOwnCode},
}

// unknownReasons 已经留过日志的没登记原因码（每个只记一次）
var unknownReasons sync.Map

// ReasonWords 一个原因码写成话（不带信号名）：工作负载不可用的取值是百分比；有码表的信号查表，没登记的写「其他原因」并留日志；
// 其余信号（K8s 事件的原因、告警条件的指标等，本身就是给人看的叫法）原样
func ReasonWords(signal, reason string) string {
	if reason == "" {
		return ""
	}
	if signal == SignalWorkloadUnavailable {
		return reason + "%"
	}
	table, ok := reasonTables[signal]
	if !ok {
		return reason
	}
	if words, ok := table.words[reason]; ok {
		return words
	}
	if _, seen := unknownReasons.LoadOrStore(signal+"/"+reason, true); !seen {
		reasonLog.Warn("原因码没有登记说法，写成「其他原因」", "signal", signal, "reason", reason)
	}
	return otherReason
}

// ReasonForModel 一个原因码交给模型的写法：K8s 自己的原因名原样（模型认原名；码表里没登记的 K8s 原因同样原样），
// AtlHyper 自己的码写「说法（原码）」，不把只有 AtlHyper 懂的码单独交出去；工作负载不可用写百分比，没有码表的信号原样
func ReasonForModel(signal, reason string) string {
	if reason == "" {
		return ""
	}
	if signal == SignalWorkloadUnavailable {
		return reason + "%"
	}
	table, ok := reasonTables[signal]
	if !ok || !table.own(reason) {
		return reason
	}
	words, ok := table.words[reason]
	if !ok {
		words = otherReason
	}
	return words + "（" + reason + "）"
}
