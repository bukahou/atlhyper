// atlhyper_master_v2/model/aiops_evidence.go
// 故障链一环的证据（GET /api/v2/aiops/incidents/{id}/evidence?lane=）：几节原始证据 + 一句「为什么说是它 / 为什么排除它」
package model

import "errors"

// ErrLaneNotFound 这起事件的故障链里没有这一环
var ErrLaneNotFound = errors.New("故障链里没有这一环")

// 证据节的种类
const (
	EvidenceKindList = "list" // 一条条（K8s 事件、有问题的 Pod）
	EvidenceKindKV   = "kv"   // 名称 → 值（内存上限、节点状况、服务现在的数）
)

// LaneEvidence 一环的证据
type LaneEvidence struct {
	LaneKey  string            `json:"laneKey"`
	Sections []EvidenceSection `json:"sections"`
	// Why 为什么说是它 / 为什么排除它；没有可说的为 null
	Why *EvidenceWhy `json:"why"`
	// TraceFocus 服务一环的链路证据先看什么：error_group = 挂在这起事件上的那一种错误（告警条件盯的，或这个服务错误率异常时最主要的一种；
	// 次数走势与样例，样例要 traces.read）；failed_requests = 错误率异常、但没认出是哪一种错误（原因见 ErrorsReason），看失败的请求；
	// latency = 这段时间最慢的请求；不是服务一环为空串
	TraceFocus string `json:"traceFocus"`
	// ErrorGroup TraceFocus = error_group 时那一种错误的指纹；其余为空串
	ErrorGroup string `json:"errorGroup"`
	// OtherErrorGroups TraceFocus = error_group 时，这个服务上除它之外还挂着几种错误；没读到、与其余情况为 null
	OtherErrorGroups *int `json:"otherErrorGroups"`
	// ErrorsReason TraceFocus = failed_requests 时为什么没认出是哪一种（LaneErrors*）；其余为空串
	ErrorsReason string `json:"errorsReason"`
	// ErrorsBasis 为什么看错误（LaneErrorsBasis*）：页面据此写「错误率异常」还是「调用出事的服务失败才连带」；看最慢的请求时为空串
	ErrorsBasis string `json:"errorsBasis"`
	// SlowRequests 画不画最慢的请求：时延异常的服务，或没有别的可看时。错误率异常、时延没异常时为 false（最慢的多半是成功的请求）
	SlowRequests bool `json:"slowRequests"`
	// SlowOperation 最慢的请求看哪个接口的：说得出是哪个接口变慢时给它的名字；空串 = 不分接口
	SlowOperation string `json:"slowOperation"`
	// TracedService 服务一环在链路里的身份（K8s Service 与链路里的服务名不同时按落点认出的那个），错误页与链路页按它打开；不是服务一环为 null
	TracedService *LaneTracedService `json:"tracedService"`
	// InvestigationHeld 调查对这一环有结论、但把握低于 InvestigationWhyMinConfidence：「为什么」用规则那句，
	// 调查的话只在调查卡里看；没有这种情况（没调查、对不上、把握够、没有 ai.analyze）为 null
	InvestigationHeld *EvidenceHeld `json:"investigationHeld"`
}

// InvestigationWhyMinConfidence 调查结论的把握到这么多才放在证据栏顶上当「为什么」；低于它退回规则那句
const InvestigationWhyMinConfidence = 0.7

// EvidenceHeld 被压下的调查结论：把握与门槛（百分数，门槛随数据下发，页面不写死）
type EvidenceHeld struct {
	Pct    int `json:"pct"`
	MinPct int `json:"minPct"`
}

// 服务一环的链路证据看什么（LaneEvidence.TraceFocus）
const (
	TraceFocusLatency        = "latency"
	TraceFocusErrorGroup     = "error_group"
	TraceFocusFailedRequests = "failed_requests"
)

// 服务一环为什么看错误（LaneEvidence.ErrorsBasis）
const (
	LaneErrorsBasisCondition = "condition"  // 开这起事件的告警条件盯的就是它的一种错误
	LaneErrorsBasisErrorRate = "error_rate" // 它自己的错误率异常
	LaneErrorsBasisAffected  = "affected"   // 它自己没有异常信号：调用出事的服务失败，被这起事件连带
)

// 要看错误、却没认出是哪一种的原因（LaneEvidence.ErrorsReason）
const (
	LaneErrorsNone            = "none"             // 读到了，这段时间没有挂在这一环上的错误种类
	LaneErrorsUnavailable     = "unavailable"      // 没读到（查询失败、超时，或种类太多没取全）：不知道，⛔ 不说成没有
	LaneErrorsBeyondRetention = "beyond_retention" // 事件那一段早于链路的保留期，已经查不到
)

// LaneTracedService 链路里的一个服务
type LaneTracedService struct {
	Service   string `json:"service"`
	Namespace string `json:"namespace"`
	// Environment 环境；空串 = 没报环境，null = 认不出（不分环境）
	Environment *string `json:"environment"`
}

// EvidenceSection 一节证据：list 用 Items，kv 用 Rows，另一个为空数组
type EvidenceSection struct {
	Kind  string         `json:"kind"`
	Title Phrase         `json:"title"`
	Items []EvidenceItem `json:"items"`
	Rows  []EvidenceRow  `json:"rows"`
	// Locked 调用人没有看这一节的权限：只给标题与要的权限，Items / Rows 为空
	Locked bool `json:"locked"`
	// Permission 锁住时要的权限；没锁为空串
	Permission string `json:"permission"`
}

// 证据里按权限裁剪的几类内容要的权限（与网关的权限名同一份，见 gateway 的对照测试）
const (
	EvidencePermInvestigation = InvestigationPermission // 「为什么」用调查结论（大模型写的话）
	EvidencePermLogs          = "logs.read"             // 依赖一环：同一时刻的日志正文
	EvidencePermProfiles      = "profiles.read"         // 运行时一环：最近一次剖析（函数名）
)

// EvidenceAccess 调用人的权限（网关给）：查询层据此决定取不取、给不给内容级的节。Can 为 nil 时一律没有
type EvidenceAccess struct {
	Can func(permission string) bool
}

// Allowed 有没有这项权限
func (a EvidenceAccess) Allowed(permission string) bool { return a.Can != nil && a.Can(permission) }

// EvidenceItem list 里的一条
type EvidenceItem struct {
	Tone Tone    `json:"tone"`
	Text Phrase  `json:"text"`
	Sub  *Phrase `json:"sub"`
	// Recorded 这一条快照里已经没有了，取自事件进行期间记下的（K8s 事件过期后）；页面加一句「事件发生时记下的」
	Recorded bool `json:"recorded"`
	// Message K8s 事件这一行最近一次的消息（K8s 原样，不进 Text 的句子）；不是 K8s 事件的行、或事件没有消息时为空串
	Message string `json:"message"`
}

// EvidenceRow kv 里的一行：数值带单位（前端只管写法），或 K8s 原样的文字（512Mi、OOMKilled、True）
type EvidenceRow struct {
	Label Phrase   `json:"label"`
	Value *float64 `json:"value"`
	Unit  string   `json:"unit"` // ms / percent / rps / count / bytes；Value 为 null 时为空串
	Text  string   `json:"text"`
	Tone  Tone     `json:"tone"`
}

// EvidenceWhy 一句判断：规则生成（source = rules）；C4 有调查结果时改用调查里的那条（source = investigation）
type EvidenceWhy struct {
	Tone   Tone   `json:"tone"`
	Phrase Phrase `json:"phrase"`
	Source string `json:"source"`
}
