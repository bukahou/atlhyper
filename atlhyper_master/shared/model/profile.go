package model

import "errors"

// 剖析树里每一帧的底色
const (
	ProfileClassOwn     = "own"     // 自己的代码
	ProfileClassLib     = "lib"     // 库和运行时
	ProfileClassBlocked = "blocked" // 协程停住的地方（离等待函数最近的那一帧）
	ProfileClassOther   = "other"   // 占比太小合并起来的「其它」
	ProfileClassRoot    = "root"    // 根（全部）
)

// ProfileNode 剖析树的一个节点（值是累计值：含所有子节点）
type ProfileNode struct {
	Name     string        `json:"name"` // 函数名；「其它」为空串
	Value    int64         `json:"value"`
	Class    string        `json:"class"`
	Children []ProfileNode `json:"children"`
}

// ProfileLabel 「占得最多的」一行的名字：常见的等待给代码，其余给函数名原文
type ProfileLabel struct {
	Code string `json:"code"` // profile.idle_conns / profile.runtime_bg / profile.telemetry；没有时为空串
	Raw  string `json:"raw"`  // 函数名
}

// ProfileTopItem 「占得最多的」一行：CPU / 内存按函数自身的值，协程按停住的地方
type ProfileTopItem struct {
	Label ProfileLabel `json:"label"`
	Value int64        `json:"value"`
	Class string       `json:"class"`
}

// ProfileTotal 整份剖析的总量
type ProfileTotal struct {
	Value int64  `json:"value"`
	Unit  string `json:"unit"` // nanoseconds / bytes / goroutines
}

// ProfileNote 那一句结论（代码 + 参数，前端按模板出文字）
type ProfileNote struct {
	Code   string         `json:"code"`
	Params map[string]any `json:"params"`
}

// ProfileRequester 谁要的这次剖析
type ProfileRequester struct {
	Kind   string `json:"kind"`   // user / plan
	Name   string `json:"name"`   // 用户名；方案时为空串
	PlanID string `json:"planId"` // 方案编号；用户时为空串
}

// ProfileSummary 列表里的一次剖析（不带树）
type ProfileSummary struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Environment 抓的是哪个环境的服务（空串 = 没报环境）；加环境之前抓的不知道，不给
	Environment *string          `json:"environment,omitempty"`
	Pod         string           `json:"pod"`
	Seconds     int              `json:"seconds"`
	CapturedAt  string           `json:"capturedAt"`
	RequestedBy ProfileRequester `json:"requestedBy"`
	Total       ProfileTotal     `json:"total"`
	Note        *ProfileNote     `json:"note"`
	SizeBytes   int              `json:"sizeBytes"`
}

// Profile 一次剖析的全部内容
type Profile struct {
	ProfileSummary
	Namespace string           `json:"namespace"`
	Service   string           `json:"service"`
	Tree      ProfileNode      `json:"tree"`
	Top       []ProfileTopItem `json:"top"`
}

// ProfileList 一个服务的剖析
type ProfileList struct {
	Items []ProfileSummary `json:"items"`
}

// ProfileTargetPod 能抓的一个 Pod
type ProfileTargetPod struct {
	Name  string `json:"name"`
	Ready bool   `json:"ready"`
}

// ProfileTargets 一个服务哪些 Pod 能抓，以及能选什么
type ProfileTargets struct {
	Instrumented bool               `json:"instrumented"`
	Reason       string             `json:"reason"` // no_pods / no_pprof_port；能抓时为空串
	Pods         []ProfileTargetPod `json:"pods"`
	Kinds        []string           `json:"kinds"`
	CPUSeconds   []int              `json:"cpuSeconds"`
	PortName     string             `json:"portName"` // 容器端口的名字（接入说明用）
}

// ProfileCaptureRequest POST /api/v2/profiles
type ProfileCaptureRequest struct {
	ClusterID string `json:"clusterId"`
	Namespace string `json:"namespace"`
	Service   string `json:"service"`
	// Environment 服务的环境（空串 = 没报环境）；不带时按快照认（这个服务只有一个环境时就是它，否则记不知道）
	Environment *string `json:"environment,omitempty"`
	Pod         string  `json:"pod"`
	Kind        string  `json:"kind"`
	Seconds     int     `json:"seconds"`
}

// ProfileCaptureBy 替谁抓（方案用）：要求者写进剖析（plan:<方案编号>），指令带上方案先定好的编号与下发者说明，
// 指令历史的来源另记（3 档自己执行的记 ai）
type ProfileCaptureBy struct {
	Requester     string
	UserID        int64
	CommandID     string
	Issuer        string
	HistorySource string
}

// 剖析的错误（网关按类型映射状态码）
var (
	ErrProfileNotFound  = errors.New("没有这次剖析")
	ErrProfileTarget    = errors.New("这个 Pod 不能抓剖析（不属于这个服务，或没有名为 pprof 的端口）")
	ErrProfileInvalid   = errors.New("剖析的参数不合格")
	ErrProfileUnreached = errors.New("没抓到：连不上剖析端口或超时")
)

// 剖析那一句结论的代码（剖析页与故障链证据共用）
const (
	ProfileNoteBlockedOnDB = "profile.blocked_on_db" // {count, pct}
	ProfileNoteBlockedMost = "profile.blocked_most"  // {function, count, pct}
	ProfileNoteTopOwn      = "profile.top_own"       // {function, pct}
	ProfileNoteTopLib      = "profile.top_lib"       // {function, pct}
)
