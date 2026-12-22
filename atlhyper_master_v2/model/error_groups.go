package model

import (
	"errors"
	"time"

	"AtlHyper/atlhyper_master_v2/codeframe"
)

// 错误合并（S4）：同一种错误 = 服务 + 错误类型 + 出错的操作。页面上的次数与曲线按需经 Agent 查，种类与每一回存在库里。

// 一种错误在这段时间里的状态
const (
	ErrorStateNew     = "new"     // 第一次出现在这段时间里
	ErrorStateBack    = "back"    // 以前出现过，之后连续 ErrorQuietHours 小时没有，这一回又有
	ErrorStateRising  = "rising"  // 这段时间的次数 ≥ 过去几天同一时段平均的 ErrorRisingFactor 倍
	ErrorStateOngoing = "ongoing" // 其余
	ErrorStateKnown   = "known"   // 有人标了已知（再变多时照样是 rising）
)

// ErrorStates 状态的全部取值（与规格的 ErrorGroupState 一致，测试核对）
var ErrorStates = []string{ErrorStateNew, ErrorStateBack, ErrorStateRising, ErrorStateOngoing, ErrorStateKnown}

// 判断用的参数（随接口下发，页面按它写说明）
const (
	ErrorQuietHours    = 24  // 又出现：之前连续多少小时没有
	ErrorRisingFactor  = 3.0 // 变多：是过去同一时段平均的几倍
	ErrorBaselineDays  = 7   // 过去几天的同一时段
	ErrorRetentionDays = 90  // 种类与回合在库里留多久（最近一次 / 结束早于这些天的删掉）
)

// ErrorBaselineMaxWindow 超过一天的时间范围不比「同一时段」（几天前的同一段已经重叠），这时不判「变多」
const ErrorBaselineMaxWindow = 24 * time.Hour

// ErrorCodeWindow 错误详情「这段代码最近的改动」看这一回开始后的多长（查代码改动时再往前多找发布）
const ErrorCodeWindow = time.Hour

// 出错的请求的分布维度（与 Agent 给的一致）
const (
	ErrorDimPod     = "pod"
	ErrorDimVersion = "version"
	ErrorDimNode    = "node"
)

// ErrErrorGroupNotFound 没有这一种错误
var ErrErrorGroupNotFound = errors.New("没有这一种错误")

// ErrorGroupRules 状态怎么判（页面写说明用）
type ErrorGroupRules struct {
	QuietHours   int     `json:"quietHours"`
	RisingFactor float64 `json:"risingFactor"`
	BaselineDays int     `json:"baselineDays"`
	// RisingApplies 这段时间能不能比「同一时段」（超过一天时不能，也就不判变多）
	RisingApplies bool `json:"risingApplies"`
}

// ErrorAffected 影响的请求
type ErrorAffected struct {
	Count int64   `json:"count"` // 涉及的请求（不同的 TraceId）
	Pct   float64 `json:"pct"`   // 占这个服务这段时间入口请求的百分比；不知道请求数时为 0
}

// ErrorGroupItem 一种错误
type ErrorGroupItem struct {
	Fingerprint string `json:"fingerprint"`
	Service     string `json:"service"`
	Namespace   string `json:"namespace"`
	// Environment 服务的环境；没报环境、旧指纹那一种（几个环境合起来）为空串
	Environment string `json:"environment"`
	Type        string `json:"type"` // 错误类型（exception.type）；空串 = 没有异常事件
	// Operation 出错的操作：路由模板，或路径里编号折叠后的段名；出错的是调用别人的那一段时为「方法 + 被调的路径」
	Operation string `json:"operation"`
	// Call 出错的是调用别人的那一段（标题写成「调用 对端：操作」）
	Call bool `json:"call"`
	// Class 类别：ErrorClassServer（服务端的：5xx、超时、连不上、异常）/ ErrorClassClient（调用方的问题：4xx、AI 调工具被退回等）
	Class string `json:"class"`
	// OperationHidden 调用别人的那一段，被调的路径是内容级：没有 traces.read 时 Operation 置空、只留 Method（ErrorCallView）
	OperationHidden bool `json:"operationHidden"`
	// Method 出错那一段的 HTTP 方法；没有为空串
	Method string `json:"method"`
	// Peer 调的是谁（被调方的主机等，属内容）；不是调用、或没有 traces.read 时为空串
	Peer string `json:"peer"`
	// PeerHidden 有对端、但没有 traces.read 所以隐去了
	PeerHidden bool `json:"peerHidden"`
	// StatusCode 这一种里最常见的 HTTP 状态码；没有为 0
	StatusCode int `json:"statusCode"`
	// SampleMessage 一条样例的信息原文，只用于显示；没有 traces.read 时为空串
	SampleMessage string        `json:"sampleMessage"`
	Count         int64         `json:"count"`
	Series        []int64       `json:"series"` // 按 stepSeconds 分桶的次数
	Affected      ErrorAffected `json:"affectedRequests"`
	FirstSeen     string        `json:"firstSeen"` // 第一次出现（库里记的，可能早于这段时间）
	LastSeen      string        `json:"lastSeen"`
	State         string        `json:"state"`
	Known         bool          `json:"known"`
	// IncidentID 这一回开始时同一时间段的事件；没有为空串
	IncidentID string `json:"incidentId"`
	// Related 同一次失败在上下游各算了一种：按操作名（与类别）对上的另一种；没有 traces.read 时为空数组（调用一侧的路径是内容级）
	Related []ErrorRelation `json:"related"`
}

// ErrorRelation 同一次失败在另一侧记下的那一种
type ErrorRelation struct {
	Fingerprint string `json:"fingerprint"`
	Service     string `json:"service"`
	Namespace   string `json:"namespace"`
	// Direction downstream：这一种是调用别人出的错，被调方自己也记了一种；upstream：这一种是收请求时出的错，调它的一方也记了一种
	Direction string `json:"direction"`
}

// ErrorRelation.Direction 的取值
const (
	ErrorRelatedDownstream = "downstream"
	ErrorRelatedUpstream   = "upstream"
)

// ErrorStateCounts 各状态的种数（筛选标签上的数）
type ErrorStateCounts struct {
	New     int `json:"new"`
	Back    int `json:"back"`
	Rising  int `json:"rising"`
	Ongoing int `json:"ongoing"`
	Known   int `json:"known"`
}

// ErrorGroupSummary 这段时间的概况
type ErrorGroupSummary struct {
	Kinds           int              `json:"kinds"`
	Occurrences     int64            `json:"occurrences"`
	ErrorRequestPct float64          `json:"errorRequestPct"` // 出错的请求占出过错的那些服务入口请求的百分比
	TopService      string           `json:"topService"`      // 出现最多的服务；没有为空串
	TopServiceCount int64            `json:"topServiceCount"`
	TopServicePct   float64          `json:"topServicePct"` // 占这段时间全部次数的百分比
	ByState         ErrorStateCounts `json:"byState"`
	// ByClass 两类各几种、共几次（不随类别筛选变：给切换的标签用）
	ByClass ErrorClassCounts `json:"byClass"`
}

// 错误的类别（ErrorGroupItem.Class、列表按类别筛）
const (
	ErrorClassServer = "server"
	ErrorClassClient = "client"
)

// ErrorClassCount 一类错误的种数与次数
type ErrorClassCount struct {
	Kinds       int              `json:"kinds"`
	Occurrences int64            `json:"occurrences"`
	ByState     ErrorStateCounts `json:"byState"`
}

// ErrorClassCounts 两类各自的种数与次数
type ErrorClassCounts struct {
	Server ErrorClassCount `json:"server"`
	Client ErrorClassCount `json:"client"`
}

// ErrorStepCounts 每个桶的次数：新出现或又出现的那几种 / 其余
type ErrorStepCounts struct {
	Fresh []int64 `json:"fresh"`
	Old   []int64 `json:"old"`
}

// ErrorGroupList GET /api/v2/errors
type ErrorGroupList struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Window 请求的这段时间（写「最近 N」用）；From / To 是分桶对齐后的起止，起点可能早出不到一个桶
	Window      DataWindow        `json:"window"`
	StepSeconds int               `json:"stepSeconds"`
	Rules       ErrorGroupRules   `json:"rules"`
	Summary     ErrorGroupSummary `json:"summary"`
	PerStep     ErrorStepCounts   `json:"perStep"`
	// Items 服务端的在前，同类里按次数从多到少（筛选后）
	Items []ErrorGroupItem `json:"items"`
	// Truncated 种类太多，只算了次数最多的那些
	Truncated bool `json:"truncated"`
	// ContentHidden 没有 traces.read：样例信息置空
	ContentHidden bool `json:"contentHidden"`
	// Services 「服务」下拉：这段时间出过错的服务与次数（多的在前，不受服务筛选影响）
	Services []ErrorServiceCount `json:"services"`
	// Environments 环境筛选：这段时间出过错的各环境与种数（只数服务端与调用方两类筛选后的，不受环境筛选影响；
	// 空串 = 未标环境）。页面只在两个以上时出筛选
	Environments []EnvironmentFacet `json:"environments"`
	// ClientRising 调用方的问题里有「变多」的（与服务端同一套门槛：Rules 的倍数与天数）：页面单独一句黄色提示，
	// 不标红、不开事件（认证坏了、路由错了时 4xx 会突然变多）；没有或这段时间不判变多时为 null。不受类别筛选影响
	ClientRising *ErrorClientRising `json:"clientRising"`
}

// ErrorClientRising 调用方的问题里变多的那几种：几种、这段时间共几次
type ErrorClientRising struct {
	Kinds       int   `json:"kinds"`
	Occurrences int64 `json:"occurrences"`
}

// ErrorServiceCount 「服务」下拉的一项：一个服务（命名空间，服务名）这段时间的出错次数
type ErrorServiceCount struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Count     int64  `json:"count"`
	// DistinguishBy 与同名的靠什么分开：名字唯一为空串，否则 namespace（规则同 DistinguishSameNames，下拉不分环境）
	DistinguishBy string `json:"distinguishBy"`
	// Selected 当前筛的就是这一项
	Selected bool `json:"selected"`
	// AnyNamespace 只带服务名的筛选（旧链接）且这个名字不止一个命名空间、或这段时间没出错：这一项不分命名空间，跳转时不带命名空间
	AnyNamespace bool `json:"anyNamespace"`
}

// ErrorStackFrame 堆栈的一帧
type ErrorStackFrame struct {
	Function string `json:"function"`
	File     string `json:"file"`
	Line     int    `json:"line"`  // 不知道为 0
	Class    string `json:"class"` // own / lib（codeframe）
}

// ErrorStack 出错的位置：从出错的那一帧往外
type ErrorStack struct {
	Frames []ErrorStackFrame `json:"frames"`
	// LibFrames 其中库和运行时的帧数（页面默认折起来）
	LibFrames int `json:"libFrames"`
	// Truncated 帧太多，只给了前面的
	Truncated bool `json:"truncated"`
	// Source 这份堆栈来自哪里：apm.ErrorSourceSpanEvent / apm.ErrorSourceLogRecord；旧版 Agent 不给，为空串
	Source string `json:"source"`
	// CallPath 先列哪几层、收起几层（按名单判的归属；代码位置到了以后以 ErrorCodeView.CallPath 为准）
	CallPath codeframe.CallPath `json:"callPath"`
}

// ErrorCodeLocation 源码位置（同一段日志记录上的 code.file.path / code.line.number）
type ErrorCodeLocation struct {
	File string `json:"file"`
	Line int    `json:"line"` // 没有为 0
}

// ErrorKill 同一段时间里同一个命名空间被终止的容器
type ErrorKill struct {
	At        string `json:"at"`
	Pod       string `json:"pod"`
	Container string `json:"container"`
	Reason    string `json:"reason"` // K8s 原样（OOMKilled、Error 等）
}

// ErrorDimension 出错的请求在某个维度上的分布
type ErrorDimension struct {
	Field string  `json:"field"` // pod / version / node
	Value string  `json:"value"`
	Count int64   `json:"count"`
	Pct   float64 `json:"pct"`
}

// ErrorDimensionValue 出错的请求全在这一个取值上的维度（如只有一个副本时的 Pod、节点、版本）
type ErrorDimensionValue struct {
	Field string `json:"field"` // pod / version / node
	Value string `json:"value"`
}

// ErrorSampleView 一条出错的请求
type ErrorSampleView struct {
	TraceID    string  `json:"traceId"`
	SpanID     string  `json:"spanId"`
	At         string  `json:"at"`
	DurationMs float64 `json:"durationMs"`
	Pod        string  `json:"pod"`
	Message    string  `json:"message"`
	// StatusCode 这一段的 HTTP 状态码；没有为 0
	StatusCode int `json:"statusCode"`
	// RootService / RootOperation 这次请求的根请求（与链路详情的根同一个判法）；查不到时为空串
	RootService   string `json:"rootService"`
	RootOperation string `json:"rootOperation"`
	// Peer 调的是谁；不是调用时为空串
	Peer string `json:"peer"`
	// ErrorSource 这一次的异常来自哪里：apm.ErrorSourceSpanEvent（span 事件）/ apm.ErrorSourceLogRecord（同一段的日志记录）/
	// apm.ErrorSourceStatusMessage（只有状态）；旧版 Agent 不给，为空串
	ErrorSource string `json:"errorSource"`
}

// ErrorLogLine 样例请求的日志
type ErrorLogLine struct {
	At       string `json:"at"`
	Service  string `json:"service"`
	Severity string `json:"severity"`
	// Level 级别类别（error / warn / info / other，按 model_v3/log 的类别表）；页面按它配色
	Level   string `json:"level"`
	Body    string `json:"body"`
	TraceID string `json:"traceId"`
}

// ErrorEpisodeView 一种错误出现的一回
type ErrorEpisodeView struct {
	StartedAt  string `json:"startedAt"`
	EndedAt    string `json:"endedAt"` // 还没结束为空串
	Count      int64  `json:"count"`
	IncidentID string `json:"incidentId"`
}

// ErrorDetailLocks 因为权限没给的部分
type ErrorDetailLocks struct {
	Content bool `json:"content"` // 没有 traces.read：堆栈、样例、信息
	Logs    bool `json:"logs"`    // 没有 logs.read：日志
}

// ErrorGroupDetail GET /api/v2/errors/{fingerprint}
type ErrorGroupDetail struct {
	Group ErrorGroupItem `json:"group"`
	// Quiet 这段时间一次都没有出现：页面标「这段时间没有出现」，不显示状态
	Quiet bool `json:"quiet"`
	// Regrouped 这段时间查不到，而库里这一种是按旧分法记的（分法变了以后没再出现）：
	// 页面写「按旧的分法记的，现在查不到」，不写「0 次」
	Regrouped bool `json:"regrouped"`
	// SplitInto 这一种现在分成的几种（最近出现的在前），怎么分的见 SplitBy：
	//   - 打开的是分法加命名空间与环境之前的指纹（旧链接、告警条件）：详情里的数是这几种合起来的；
	//   - 打开的是异常类型为空的那一种：按同一段日志记录里的异常类型分出去的几种，详情里的数只算还留在这一种里的。
	// 都不是时为空数组
	SplitInto []ErrorGroupRef `json:"splitInto"`
	// SplitBy SplitInto 是怎么分的：ErrorSplitByNamespaceEnv / ErrorSplitByExceptionType；SplitInto 为空时为空串
	SplitBy     string          `json:"splitBy"`
	From        string          `json:"from"`
	To          string          `json:"to"`
	StepSeconds int             `json:"stepSeconds"`
	Rules       ErrorGroupRules `json:"rules"`
	Kills       []ErrorKill     `json:"kills"`
	// Dimensions 有两个以上取值的维度，按取值列比例；DimensionsOnly 只有一个取值、出错的请求全在它上面的维度（页面写成一句「都出在 …」）
	Dimensions     []ErrorDimension      `json:"dimensions"`
	DimensionsOnly []ErrorDimensionValue `json:"dimensionsOnly"`
	Stack          *ErrorStack           `json:"stack"` // 样例里没有堆栈或没有 traces.read 时为 null
	// CodeLocation 没有调用栈时（按操作归类），样例里同一段日志记录上的源码位置；有堆栈、日志里也没有、没有 traces.read 时为 null
	CodeLocation *ErrorCodeLocation `json:"codeLocation"`
	Samples      []ErrorSampleView  `json:"samples"`
	Logs         []ErrorLogLine     `json:"logs"`
	Episodes     []ErrorEpisodeView `json:"episodes"`
	Locks        ErrorDetailLocks   `json:"locks"`
	// CodeWindow 「这段代码最近的改动」查哪段时间：页面原样拿去调代码改动接口
	CodeWindow ErrorCodeWindowRange `json:"codeWindow"`
	// 归纳（error_detail.go）：都出在哪、第几回、几条样例有什么相同
	Concentration ErrorConcentration `json:"concentration"`
	Recurrence    ErrorRecurrence    `json:"recurrence"`
	SampleCommon  ErrorSampleCommon  `json:"sampleCommon"`
	// Incident 挂着的那起事件（还开着的这一回，没有时取这段时间对应的那一回记下的）；没有、或调用方没要时为 null
	Incident *ErrorIncidentView `json:"incident"`
}

// ErrorCodeWindowRange 代码改动的查询时段：这一回（没有回合时取第一次出现）开始起 ErrorCodeWindow，不超过现在
type ErrorCodeWindowRange struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Env 按这个环境找仓库登记（代码改动接口的 env）；没报环境、旧指纹那一种不给（不分环境）
	Env *string `json:"env,omitempty"`
}

// ErrorFingerprintLen 一种错误的指纹：sha256 十六进制的前 16 位（errorgroups.Fingerprint 算出）
const ErrorFingerprintLen = 16

// ValidErrorFingerprint 指纹的写法对不对：16 位十六进制小写（地址里的指纹、告警条件的对象都按它判）
func ValidErrorFingerprint(fp string) bool {
	if len(fp) != ErrorFingerprintLen {
		return false
	}
	for _, c := range fp {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// ErrorRecentCount 一种错误最近一段时间出现的次数（告警条件每轮读）
type ErrorRecentCount struct {
	Service   string
	Namespace string
	Count     int64
	// Regrouped 库里这一种是按旧分法记的、分法变了以后没再出现：读不到（不是 0）
	Regrouped bool
}

// ErrorCountSeries 一种错误按格的次数（告警条件回放用）：第 i 格是 [From + i·Step, From + (i+1)·Step)
type ErrorCountSeries struct {
	From        time.Time
	StepSeconds int
	Buckets     []int64
}

// ErrorGroupBrief 一种错误的名目（⌘K 搜索用：库里记着的，不查次数）
type ErrorGroupBrief struct {
	Fingerprint string
	Service     string
	Namespace   string
	Environment string // 没报环境、旧指纹（几个环境合起来）为空串
	Type        string
	Operation   string
	Call        bool // 出错的是调用别人的那一段（被调的路径对没有 traces.read 的人隐去，见 ErrorCallView）
	Peer        string
	Method      string
	StatusCode  int // 最近一次记到的最常见的 HTTP 状态码；没有为 0
	// Regrouped 按旧分法记下的、分法变了以后没再出现（现在的分法不会再算出这个指纹，或还没再出现过）
	Regrouped bool
}

// StepTargetName AI 的步骤（调查、提问页）里按指纹查这种错误时「看的是什么」：服务 · 错误类型；没有类型时服务 · 出错的操作；
// 调用别人出的错没有类型时只写方法（被调的路径与对端属内容级，步骤对没有 traces.read 的人也显示）
func (b *ErrorGroupBrief) StepTargetName() string {
	what := b.Type
	if what == "" {
		what = b.Operation
		if b.Call {
			what = b.Method
		}
	}
	svc := b.Service
	if b.Namespace != "" {
		svc = b.Namespace + "/" + b.Service
	}
	if what == "" {
		return svc
	}
	return svc + " · " + what
}

// ErrorCallView 一种错误给调用者看的「出错的操作」与「调的是谁」。调用别人出的错，被调的路径（操作名）与对端
// 来自链路段的属性，属内容级（外部接口的路径里可能带令牌、设备标识、存储键）：没有 traces.read 时都隐去，
// 只留「是调用」这件事（与方法、状态码）。错误列表、错误详情、⌘K 搜索都经这一处
func ErrorCallView(call, canReadContent bool, operation, peer string) (op, pr string, opHidden, peerHidden bool) {
	if !call || canReadContent {
		return operation, peer, false, false
	}
	return "", "", true, peer != ""
}

// ErrorGroupRef 一种错误的名目（详情里「现在分成的几种」）
type ErrorGroupRef struct {
	Fingerprint string `json:"fingerprint"`
	Service     string `json:"service"`
	Namespace   string `json:"namespace"`
	Environment string `json:"environment"`
	// ErrorType 这一种的异常类型（按异常类型分出去的几种，页面按它写按钮）
	ErrorType string `json:"errorType"`
}

// ErrorGroupDetail.SplitBy 取值
const (
	// ErrorSplitByNamespaceEnv 分法加命名空间与环境：旧指纹那一种按命名空间与环境分成几种
	ErrorSplitByNamespaceEnv = "namespace_env"
	// ErrorSplitByExceptionType 异常类型认同一段日志记录里的：异常类型为空的那一种按日志里的异常类型分出几种
	ErrorSplitByExceptionType = "exception_type"
)
