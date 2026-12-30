package model

import (
	"errors"
	"time"

	"AtlHyper/model_v3/probe"
)

// 一个域名现在的状态（后端判，前端只上色）
const (
	ProbeStateOK      = "ok"      // 最近一次打得开
	ProbeStateFailing = "failing" // 最近失败了，但还没到连续失败的次数
	ProbeStateDown    = "down"    // 连续失败够次数：打不开
	ProbeStateUnknown = "unknown" // 这段时间没有探测结果，或还下不了结论（标签 awaiting）
	// ProbeStateUnverified 有应用回应、但不知道好不好：没人填过检查地址，默认打开的首页回 4xx，也从来没打开成功过。
	// 不算失败、不开事件，也不算打得开
	ProbeStateUnverified = "unverified"
	// ProbeStateInsideBlocked 从集群里面连不上，说不出外面打不打得开：从来没从里面打开成功过，或有人确认过从外面打得开。
	// 探测是从集群里面打的，路由器不支持绕回来时就是这样。不算失败、不开事件，也不算打得开
	ProbeStateInsideBlocked = "inside_blocked"
)

// 状态条一格的状态
const (
	ProbeBarOK      = "ok"      // 这半小时都打得开
	ProbeBarPartial = "partial" // 有失败
	ProbeBarDown    = "down"    // 全部失败
	ProbeBarNone    = "none"    // 没有探测
	// ProbeBarUnverified 没有失败，但有的回应不知道算不算好（同 ProbeStateUnverified）
	ProbeBarUnverified = "unverified"
)

// 右侧的标签
const (
	ProbeTagReachable    = "reachable"
	ProbeTagRedirected   = "redirected" // 打得开，最近一次回的是 3xx（标签写状态码）
	ProbeTagFailing      = "failing"    // 刚失败、还没到门槛（标签写连续失败几次）
	ProbeTagUnreachable  = "unreachable"
	ProbeTagCertExpiring = "cert_expiring"
	ProbeTagNoData       = "no_data"
	ProbeTagUnverified   = "unverified" // 有回应但不知道好不好：该填一个检查地址
	// ProbeTagInsideBlocked 从里面连不上，要人从外面打开试一次；ProbeTagConfirmedOutside 试过、确认过打得开
	ProbeTagInsideBlocked    = "inside_blocked"
	ProbeTagConfirmedOutside = "confirmed_outside"
	ProbeTagAwaiting         = "awaiting" // 有结果但还下不了结论：刚改过检查地址，等下一次探测
)

// 判断用的参数（后端一处定义，随响应下发）
const (
	ProbeBarSeconds            = 1800                        // 状态条一格半小时
	ProbeBarCount              = 48                          // 最近 24 小时
	ProbeCertWarnDays          = 7                           // 证书剩余不到几天算快到期
	ProbeCertRenewLookbackDays = probe.CertRenewLookbackDays // 回看几天判断有没有续期（与 Agent 取数的回看期同一份）
	// ProbeRecoverSeconds 打不开之后多久算恢复：这么长时间里每一次探测都打得开，中间失败一次重新计时
	// （自带检测「从外面打不开」与看「从外面连续失败次数」的条件共用；时好时坏期间事件一直进行中）
	ProbeRecoverSeconds = 600
	// ProbeImpactMinFailures 连续失败到几次，域名算被一起事件连带（事件的被连带对象；与开事件的门槛 FailAfter 无关）
	ProbeImpactMinFailures = 2
)

// ProbeLast 最近一次探测
type ProbeLast struct {
	At         string       `json:"at"`
	Scheme     string       `json:"scheme"`     // https / http：只开了 80 端口的入口按 http 打，没有证书
	StatusCode int          `json:"statusCode"` // 没收到回应为 0
	ErrorType  string       `json:"errorType"`  // 收到回应为空串；否则 dns / connect / tls / timeout / other
	PhasesMs   probe.Phases `json:"phasesMs"`
	TotalMs    float64      `json:"totalMs"`
}

// ProbeCert 证书
type ProbeCert struct {
	NotAfter string `json:"notAfter"`
	DaysLeft int    `json:"daysLeft"`
	// Renewing 回看期内到期时间往后推过（续过期）
	Renewing bool `json:"renewing"`
	Expiring bool `json:"expiring"` // 剩余不到 ProbeCertWarnDays 天且没有续期迹象
}

// ProbeOutside 谁、什么时候确认过从外面打得开
type ProbeOutside struct {
	By string `json:"by"` // 看不到操作人的为空串
	At string `json:"at"`
}

// ProbeOutsideInput PUT /api/v2/probes/outside/{host}：确认从外面打得开；reachable 为假是撤回
type ProbeOutsideInput struct {
	ClusterID string `json:"clusterId"`
	Reachable *bool  `json:"reachable"`
}

// ProbeBar 状态条的一格
type ProbeBar struct {
	From  string `json:"from"`
	State string `json:"state"`
}

// ProbeItem 一个对外域名
type ProbeItem struct {
	Host string `json:"host"`
	// EnvGroup 属于哪一组环境（apm.EnvGroupOf，按它转给的服务认）；说不出来时为空串
	EnvGroup            string     `json:"envGroup"`
	Path                string     `json:"path"`
	Expect              string     `json:"expect"`
	State               string     `json:"state"`
	ConsecutiveFailures int        `json:"consecutiveFailures"`
	FailAfter           int        `json:"failAfter"`
	Bars                []ProbeBar `json:"bars"`
	Last                *ProbeLast `json:"last"` // 没有探测过为 null
	Cert                *ProbeCert `json:"cert"` // 没拿到证书为 null
	Tag                 string     `json:"tag"`
}

// ProbeResponder 一次探测收到的回应是谁回的：回应头 Server（截短，回应里没有为空串）与媒体类型，
// 媒体类型与这个域名正常时（最近一次打得开的那次）的比：ProbeContentType*
type ProbeResponder struct {
	Server           string `json:"server"`
	ContentType      string `json:"contentType"`
	ContentTypeMatch string `json:"contentTypeMatch"`
	// UsualContentType 正常时的媒体类型；最近几次里没有打得开、记下了回应头的为空串
	UsualContentType string `json:"usualContentType"`
}

// 这次回应的媒体类型与正常时比
const (
	ProbeContentTypeSame      = "same"      // 与正常时相同
	ProbeContentTypeDifferent = "different" // 与正常时不同（多半不是应用自己回的）
	ProbeContentTypeUnknown   = "unknown"   // 没有可比的（最近几次没有打得开的那次）
)

// ProbeFailure 最近一次没打开：时刻、状态码 / 错误类别，收到回应时是谁回的
type ProbeFailure struct {
	At         string `json:"at"`
	StatusCode int    `json:"statusCode"` // 没收到回应为 0
	ErrorType  string `json:"errorType"`  // 收到回应为空串
	// Responder 收到回应且记下了回应头时给；没收到回应、或改版前的 Agent 探测的为 null（不知道）
	Responder *ProbeResponder `json:"responder"`
}

// ProbeList GET /api/v2/probes
type ProbeList struct {
	Items        []ProbeItem `json:"items"`
	BarSeconds   int         `json:"barSeconds"`
	CertWarnDays int         `json:"certWarnDays"`
	// Reason 探测结果为什么没有（ProbeReason*）；发得出去或不知道时为空串
	Reason string `json:"reason"`
}

// ProbeReasonNoOTLPEndpoint Agent 没配 OTLP 出口：探测照跑，结果发不到采集器，页面上没有数据
const ProbeReasonNoOTLPEndpoint = "no_otlp_endpoint"

// ProbeSeriesPoint 一个域名按时间分格的次数与各段平均耗时
type ProbeSeriesPoint struct {
	At     string `json:"at"`
	Count  int64  `json:"count"`
	Failed int64  `json:"failed"` // 没打开的次数（按这个域名的期望）
	// Unverified 有回应（4xx）但不知道好不好的次数（同 ProbeStateUnverified），不在 Failed 里
	Unverified int64        `json:"unverified"`
	PhasesMs   probe.Phases `json:"phasesMs"`
	TotalMs    float64      `json:"totalMs"`
}

// ProbeSeries GET /api/v2/probes/{host}/series：曲线与它下面那一行说明说的是同一段（Window）
type ProbeSeries struct {
	Host          string             `json:"host"`
	Window        string             `json:"window"`
	BucketSeconds int                `json:"bucketSeconds"`
	Points        []ProbeSeriesPoint `json:"points"`
	// Count / Failed 这段时间探测了几次、几次没打开（各格相加，按这个域名的期望）
	Count  int64 `json:"count"`
	Failed int64 `json:"failed"`
	// Unverified 有回应（4xx）但不知道好不好的次数，不在 Failed 里
	Unverified int64 `json:"unverified"`
	// LastFailure 这段时间里最近一次没打开的（谁回的）；都打开了、没有探测，或 Agent 取不到（旧版不认得这个查询）为 null
	LastFailure *ProbeFailure `json:"lastFailure"`
}

// ProbeTargetView 一个域名的探测配置
type ProbeTargetView struct {
	Host            string `json:"host"`
	Path            string `json:"path"`
	Expect          string `json:"expect"`
	IntervalSeconds int    `json:"intervalSeconds"`
	FailAfter       int    `json:"failAfter"`
	Configured      bool   `json:"configured"` // false = 用的默认值
	UpdatedBy       string `json:"updatedBy"`
	UpdatedAt       string `json:"updatedAt"`
}

// ProbeConfigOptions 编辑时可选的范围（后端给，前端不另写一份）
type ProbeConfigOptions struct {
	Expects      []string `json:"expects"`
	IntervalMin  int      `json:"intervalMin"`
	IntervalMax  int      `json:"intervalMax"`
	FailAfterMin int      `json:"failAfterMin"`
	FailAfterMax int      `json:"failAfterMax"`
}

// ProbeConfigList GET /api/v2/probes/config
type ProbeConfigList struct {
	Items   []ProbeTargetView  `json:"items"`
	Options ProbeConfigOptions `json:"options"`
}

// ProbeConfigInput PUT /api/v2/probes/config/{host} 的请求体（都必填：缺字段不落成零值）
type ProbeConfigInput struct {
	ClusterID       string  `json:"clusterId"`
	Path            *string `json:"path"`
	Expect          *string `json:"expect"`
	IntervalSeconds *int    `json:"intervalSeconds"`
	FailAfter       *int    `json:"failAfter"`
}

// ErrProbeHostUnknown 这个集群的路由里没有这个域名
var ErrProbeHostUnknown = errors.New("这个集群没有这个对外域名")

// ProbeHostStatus 通知模块的两项检测用：一个域名打不打得开、证书快不快到期
type ProbeHostStatus struct {
	Host string
	// Known 这段时间有探测结果；没有时两项都不判（不当成恢复）
	Known               bool
	Down                bool
	ConsecutiveFailures int
	FailAfter           int
	// LastFailureAt 最近几次里最近一次没打开的时刻；最近几次都打得开时为零（恢复计时用：两轮判断之间失败过也看得到）
	LastFailureAt time.Time
	// RecoveredAt 最近一次没打开之后第一次打得开的那次（入口一类事件的服务恢复时刻）；最近一次就没打开、
	// 最近几次都打得开、没有结果或时刻读不出时为零
	RecoveredAt time.Time
	// FailingSince 现在这一段连续失败从哪一次开始；最近一次打得开、或开始得太早已看不到时为零
	FailingSince time.Time
	// InsideBlocked 从集群里面连着连不上够次数，而说不出外面打不打得开（ProbeStateInsideBlocked）；不在 Down 里
	InsideBlocked bool
	// OutsideConfirmed 有人确认过从外面打得开；没有为 nil
	OutsideConfirmed *ProbeOutside
	LastErrorType    string
	LastStatusCode   int
	CertKnown        bool
	CertExpiring     bool
	CertDaysLeft     int
	CertNotAfter     string
}

// ProbeAttemptView 一次探测：打没打得开（按这个域名的期望判）、状态码、失败类别
type ProbeAttemptView struct {
	At   string
	Path string // 这次打开的路径
	OK   bool
	// Unverified 有回应（4xx）但不知道好不好：不算打得开，也不算失败
	Unverified bool
	StatusCode int    // 没收到回应为 0
	ErrorType  string // 收到回应为空串；否则 dns / connect / tls / timeout / other
	// Responder 谁回的；没收到回应或没记下回应头为 nil
	Responder *ProbeResponder
}

// ProbeCriteria 一个域名打开哪个地址、怎样算没打开
type ProbeCriteria struct {
	probe.Target
	// Configured 有人填过；false = 用的默认值
	Configured bool
	// ClientErrorUnverified 现在的 4xx 只说明有应用回应、不知道好不好，不算没打开（没人填过检查地址，也从来没打开成功过）
	ClientErrorUnverified bool
}

// ProbeHostEvidence 一个域名最近几次探测与证书（故障链外部一环的证据、AI 读探测结果用，不直接对外）
type ProbeHostEvidence struct {
	Host     string
	Attempts []ProbeAttemptView // 新 → 旧
	Last     *ProbeLast         // 最近一次（耗时分段）；没探测过为 nil
	Cert     *ProbeCert         // 没拿到证书为 nil
	// Criteria 这个域名打开哪个地址、怎样算没打开
	Criteria ProbeCriteria
	// State 现在的状态（ProbeState*，与探测页同一个判断）；ConsecutiveFailures 从最近一次往回连续几次没打开
	State               string
	ConsecutiveFailures int
}
