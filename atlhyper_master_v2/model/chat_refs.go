package model

// ChatRef 回答引用过的一个对象：回答结束时取的现在的值与最近的曲线（随消息存下，回看时看到的是当时的样子）
type ChatRef struct {
	Kind      string `json:"kind"`      // service / pod / deployment / node / incident / ingress（Name 为域名）
	Namespace string `json:"namespace"` // 集群级对象（节点）与事件为空串
	Name      string `json:"name"`      // 事件为事件编号
	// Metric 这张卡片显示的是什么（前端按它出名字与单位）
	Metric string   `json:"metric"`
	Value  *float64 `json:"value"` // 没有数值时为 null
	// Of deployment.ready 的期望副本数；其余为 null
	Of   *float64 `json:"of"`
	Unit string   `json:"unit"` // ms / percent / bytes / count / ""
	// Status pod.status / pod.memory：Pod 的原因或 phase（K8s 原样）；incident.state：事件状态代码；其余为空串
	Status   string `json:"status"`
	Severity string `json:"severity"` // incident.state：峰值严重度；其余为空串
	// Points 最近的曲线（旧 → 新，最多 ChatRefPoints 个点）；没有曲线时为空数组
	Points []float64 `json:"points"`
}

// 卡片显示的指标
const (
	ChatRefServiceP95      = "service.p95"
	ChatRefNodeMemory      = "node.memory"
	ChatRefPodStatus       = "pod.status"
	ChatRefPodMemory       = "pod.memory" // 内存：unit = percent 时是占上限的百分比，bytes 时是字节；Status 照样带 Pod 的原因或 phase
	ChatRefDeploymentReady = "deployment.ready"
	ChatRefIncidentState   = "incident.state"
	ChatRefIngressErrors   = "ingress.error_rate" // 入口：经这个域名的请求错误率（百分数，各后端按请求量合）
)

// ChatRefPoints 迷你曲线最多几个点（快照里每分钟一个点，即最近半小时）
const ChatRefPoints = 30

// 「你还可以」的按钮（前端按代码出文字、检查权限、决定去哪儿）
const (
	ChatActionReviewPlan = "review_plan" // target = 事件编号：这起事件有等批准的方案
	ChatActionViewChain  = "view_chain"  // target = 事件编号
	ChatActionScale      = "scale"       // target = namespace/name 的 Deployment
)

// ChatRefs 一次回答的引用与按钮
type ChatRefs struct {
	Refs    []ChatRef       `json:"refs"`
	Actions []InsightAction `json:"actions"`
}
