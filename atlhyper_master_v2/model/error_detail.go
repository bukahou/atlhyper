package model

// error_detail.go 错误详情页要的归纳：都出在哪、以前出现过几回、几条样例有什么相同、挂着的事件查到哪一步。
// 归纳在后端一处，页面只按码套文案；原始的数（比例、每一回、每条样例）仍在 ErrorGroupDetail 里

// 出错的请求都出在哪（ErrorConcentration.Kind）
const (
	ErrorAtNothing     = "empty"        // 这段时间没有出错的请求
	ErrorAtOnePod      = "one_pod"      // 全在一个 Pod 上
	ErrorAtOneNode     = "one_node"     // 几个 Pod，都在一个节点上
	ErrorAtMostlyPod   = "mostly_pod"   // 几个 Pod 都有，绝大多数在一个上
	ErrorAtEvenPods    = "even_pods"    // 几个 Pod 都有，比例相近
	ErrorAtSeveralPods = "several_pods" // 几个 Pod 都有，多少不一
	ErrorAtNoPattern   = "none"         // 没有共同点（太分散，或有的请求没带 Pod）
	ErrorAtUnknown     = "unknown"      // 出错的请求没带 Pod 与节点，看不出
)

// ErrorConcentration 出错的请求都出在哪，归纳成一种
type ErrorConcentration struct {
	Kind string `json:"kind"`
	// Pod one_pod 时是哪一个；mostly_pod 时是最多的那一个；其余为空串
	Pod string `json:"pod"`
	// Node 全在一个节点上时是哪一个（one_pod、one_node）；其余为空串
	Node string `json:"node"`
	// Pods 出过错的有几个 Pod；不知道为 0
	Pods int `json:"pods"`
	// Pct mostly_pod 时最多的那一个占的百分比；其余为 0
	Pct float64 `json:"pct"`
}

// ErrorRecurrence 看的这段时间对应哪一回、在它之前还出现过几回
type ErrorRecurrence struct {
	// Current 这段时间结束之前开始的最近一回；还没有记下的回合为 null
	Current *ErrorEpisodeView `json:"current"`
	// Previous 再往前一回；没有为 null
	Previous *ErrorEpisodeView `json:"previous"`
	// Earlier 在 current 之前出现过几回；EarlierAtLeast = 只读了最近几回，实际可能更多
	Earlier        int  `json:"earlier"`
	EarlierAtLeast bool `json:"earlierAtLeast"`
	// SeenBefore 第一次出现比记下来的最早一回还早：更早的那些没有单独记成一回，不能说成「第一次」「只有这几回」
	SeenBefore bool `json:"seenBefore"`
}

// ErrorSampleCommon 几条样例有什么相同：相同的只说一次，表里只列不同的地方。没有样例、没有 traces.read 时都为假
type ErrorSampleCommon struct {
	// SameMessage 每条的错误信息都一样，Message 是那一句（都没有信息时为空串）
	SameMessage bool   `json:"sameMessage"`
	Message     string `json:"message"`
	// SameRequest 每条的根请求都是同一个；RootService / RootOperation 只在它不是这种错误自己的服务与操作时给（别的服务发起的）
	SameRequest   bool   `json:"sameRequest"`
	RootService   string `json:"rootService"`
	RootOperation string `json:"rootOperation"`
}

// 挂着的事件查到哪一步（ErrorIncidentView.Investigation）：InvestigationNone / Running / Done / Failed，加上下面这一种
const ErrorInvestigationHidden = "hidden" // 没有读调查结论的权限

// ErrorIncidentView 错误详情里挂着的那起事件
type ErrorIncidentView struct {
	ID          string `json:"id"`
	SubjectType string `json:"subjectType"`
	SubjectName string `json:"subjectName"`
	State       string `json:"state"` // 事件的阶段（同事件列表的 state）
	// Investigation 查到哪一步；ConfidencePct 查完时对根本原因的把握（0–100，其余为 0）；HasFix 查完时给了改法（方案或代码修改建议）
	Investigation string `json:"investigation"`
	ConfidencePct int    `json:"confidencePct"`
	HasFix        bool   `json:"hasFix"`
	// CauseKind 原因分两栏的：查清了哪一样（CauseKind*），CausePct 对那一样的把握（0–100）；以前只有一句的报告、没查完时为空串与 0
	CauseKind string `json:"causeKind"`
	CausePct  int    `json:"causePct"`
}
