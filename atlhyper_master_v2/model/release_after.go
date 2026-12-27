package model

// 一次发布之后，背后的一个服务怎么样
const (
	ReleaseWatching   = "watching"    // 刚发布，还没到看得出的时候
	ReleaseFineSoFar  = "fine_so_far" // 先看过一次没有变差，满 SideMinutes 再定
	ReleaseFine       = "fine"        // 之后没有变差
	ReleaseStillWorse = "still_worse" // 变差了，现在还高过发布那时这个服务平时的上沿
	ReleaseRecovered  = "recovered"   // 变差过，现在回到了那时平时的范围以内
	ReleaseUnclear    = "unclear"     // 变差过，现在的请求太少，看不出好了没有
	// ReleaseReplacedWorse 变差过，没等好又发了一版、和原来不一样了：现在怎么样归后一版说（后一版没带来变化的，仍算这一版还没好）
	ReleaseReplacedWorse = "replaced_worse"
	// ReleaseAlreadyWorse 发布之前就在变差，之后没有更差：不是这次发布带来的；ReleaseAlreadyRecovered 发布之前就在变差，之后好了
	ReleaseAlreadyWorse     = "already_worse"
	ReleaseAlreadyRecovered = "already_recovered"
	// ReleaseBlip 只在换版那几分钟变差过，换完之后没有
	ReleaseBlip = "blip"

	ReleaseReplaced   = "replaced"    // 还没到看得出的时候又发了一版
	ReleaseFewSamples = "few_samples" // 之后的请求太少，看不出
	// ReleaseFewAfterSwitch 整个发布后看着变差，但换完之后剩下的请求太少，分不出是换版时的事还是新版的事
	ReleaseFewAfterSwitch = "few_after_switch"
	ReleaseNoRequests     = "no_requests" // 之后一个请求也没有
	ReleaseNoBaseline     = "no_baseline" // 发布那时还不知道它平时的样子，比不出
	ReleaseUnread         = "unread"      // 到时候了，前后的数没查到
)

// 变差的是哪一样
const (
	ReleaseWorseErrors = "errors" // 错误变多
	ReleaseWorseSlower = "slower" // 变慢
	ReleaseWorseGone   = "gone"   // 请求几乎没了
)

// ReleaseCheckPending 刚记下、还没算的那一份
const ReleaseCheckPending = "{}"

// ReleaseCheck 一次发布的前后对比：后台算一次，跟着那条发布存；总览、变更、服务清单、服务详情、AI 工具都读它
type ReleaseCheck struct {
	// Judged 算过；Final 满 SideMinutes（或后一版顶掉它）那一次也算完了，之后只看好了没有
	Judged bool `json:"judged,omitempty"`
	Final  bool `json:"final,omitempty"`
	// ReplacedAt 同一个对象后一版的时刻（RFC 3339）；没有为空串
	ReplacedAt string `json:"replacedAt,omitempty"`
	// RolledOutAt 这一版换完的时刻（RFC 3339）；看不出、还没换完为空串。Swapping 上一次看时还在换
	RolledOutAt string `json:"rolledOutAt,omitempty"`
	Swapping    bool   `json:"swapping,omitempty"`
	// LookedTo 已经看到哪一刻为止（RFC 3339）；没看过为空串
	LookedTo string `json:"lookedTo,omitempty"`
	// LookedBack 后一版看完之后回头看过它了（没来得及看就被顶掉的、没换完就退回去的）
	LookedBack bool `json:"lookedBack,omitempty"`
	// Services 背后各个看得到请求的服务；算过而为空 = 认不出（看不到请求的工作负载）
	Services []CheckedService `json:"services,omitempty"`
}

// CheckedService 其中一个服务
type CheckedService struct {
	Namespace   string          `json:"namespace"`
	Name        string          `json:"name"`
	Environment string          `json:"environment,omitempty"` // 认不准是哪个环境时为空串
	Compare     *ReleaseCompare `json:"compare"`
	// OthersPerMin 发布前那一段里别的服务合起来每分钟几个请求：请求几乎没了时，看是不是大家一起少了
	OthersPerMin float64 `json:"othersPerMin,omitempty"`
	// Now 变差了的、发布前就在变差的，现在怎么样：ReleaseStillWorse / ReleaseRecovered / ReleaseUnclear；都不是为空串
	Now string `json:"now,omitempty"`
	// Superseded 后面有一版看过了、和这一版不一样了：现在怎么样归那一版说，这一版不再看
	Superseded bool `json:"superseded,omitempty"`
	// RecoveredAt 看到它好了的时刻（RFC 3339）；好过之后不再改
	RecoveredAt string `json:"recoveredAt,omitempty"`
}

// ReleaseOutcome 一个服务在一次发布之后怎么样
type ReleaseOutcome struct {
	Namespace   string `json:"namespace"`
	Name        string `json:"name"`
	Environment string `json:"environment"` // 认不准是哪个环境时为空串
	// At 那次发布的时刻（RFC 3339）
	At string `json:"at"`
	// State ReleaseWatching …… ReleaseUnread
	State string `json:"state"`
	// Minutes watching：发布到现在几分钟；fine_so_far：看过的是头几分钟；replaced：几分钟后又发了一版；其余为 0
	Minutes int `json:"minutes"`
	// Worse 变差的、发布前就在变差的、只在换版时变差过的几项，错误在前；都没有为空数组
	Worse []ReleaseWorseMetric `json:"worse"`
	// Switching blip：换版那几分钟；其余为 null
	Switching *ReleaseSwitching `json:"switching"`
}

// ReleaseWorseMetric 变差的一项：从多少到多少
type ReleaseWorseMetric struct {
	Kind string `json:"kind"` // errors / slower / gone
	// Metric errorPct（0–100）/ p95Ms / p99Ms / perMinute（请求几乎没了：每分钟几个请求）：变慢时写 P95，P95 没涨、只有 P99 涨了时写 P99
	Metric string `json:"metric"`
	// Before 发布前；那时没有请求为 null
	Before *float64 `json:"before"`
	After  float64  `json:"after"`
	// Usual 平时最多多少（判的是错误率与 P99）；写的是 P95 时为 null
	Usual *float64 `json:"usual"`
	// Minutes 「从多少」取的是发布前最后几分钟
	Minutes int `json:"minutes"`
	// Settled 换完之后是多少：只在换版时变差过的才有，其余为 null
	Settled *float64 `json:"settled"`
}

// ReleaseAfter 一条发布（或合成一行的几个组件）之后有没有变差：要写出来的几句，最要紧的在前
type ReleaseAfter struct {
	Tone Tone `json:"tone"` // 有变差了、现在还没好的为 warn，其余 ok / unknown
	// Services 背后看得到请求的服务有几个
	Services int                `json:"services"`
	Parts    []ReleaseAfterPart `json:"parts"`
}

// ReleaseAfterPart 其中一句：几个服务是同一种情形
type ReleaseAfterPart struct {
	State string `json:"state"` // 同 ReleaseOutcome.State
	// Kind 变差过的、发布前就在变差的、只在换版时变差过的是哪一样（errors / slower / gone）；都不是为空串
	Kind  string `json:"kind"`
	Count int    `json:"count"`
	// Names 点名的几个（有 Kind 的才点名，换版时慢了一下的不点），More 没点到的还有几个
	Names   []string `json:"names"`
	More    int      `json:"more"`
	Minutes int      `json:"minutes"` // 同 ReleaseOutcome.Minutes，几个不一样时取最大的
	Failed  int64    `json:"failed"`  // 换版时出过错的：这几个服务一共失败了几个请求；其余为 0
}
