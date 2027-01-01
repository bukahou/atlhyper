package model

// SLO 页一行里写给人看的几样：没达标的是哪一项、还能错几次、多久用完、失败多半出在谁、从外面打开的结果有没有取到

// 没达标的是哪一项（DomainSLOResponseV2.Missed）
const (
	SLOMissedAvailability = "availability"
	SLOMissedLatency      = "latency"
)

// 照现在的速度多久用完（SLOOutlook.Code）
const (
	SLOOutlookLasts        = "lasts"         // 没在烧：照现在的速度，目标窗口里用不完
	SLOOutlookExhausts     = "exhausts"      // 在烧：照现在的速度 Seconds 之后用完
	SLOOutlookExhausted    = "exhausted"     // 已经用完了；Over 是比允许的多错了几次
	SLOOutlookNoRoom       = "no_room"       // 请求还少，一次都不能错
	SLOOutlookPaceUnknown  = "pace_unknown"  // 还有剩余，但这一轮没读到最近出错的快慢
	SLOOutlookTooEarly     = "too_early"     // 数据还太少，先不下结论
	SLOOutlookNoRequests   = "no_requests"   // 目标窗口里没有请求
	SLOOutlookNotCollected = "not_collected" // 这一轮没读到目标窗口的数据
)

// SLOOutlook 还能错几次、照现在的速度多久用完（都按目标窗口）
type SLOOutlook struct {
	Code string `json:"code"`
	// Left 还能错几次；Over 已经用完时比允许的多错了几次。说不出来时都是 0（看 Code）
	Left    int64 `json:"left"`
	Over    int64 `json:"over"`
	Seconds int64 `json:"seconds"` // 只有 exhausts 才有
	// Tone 剩得多不多（ToneOK / ToneWarn / ToneCrit）；说不出来时为 ToneUnknown
	Tone Tone `json:"tone"`
}

// SLOErrorsFrom 出错的请求大半来自哪个后端服务、占百分之几
type SLOErrorsFrom struct {
	Namespace string  `json:"namespace"`
	Service   string  `json:"service"`
	Pct       float64 `json:"pct"`
}

// SLOProbes 各行的 Probe 从哪来：这一次没取到时是为什么；取到了但没有结果时缺什么
type SLOProbes struct {
	Unread string `json:"unread"` // 没取到的原因（offline / timeout / failed）；取到了为空串
	Reason string `json:"reason"` // 探测结果为什么没有（ProbeReason*）；发得出去或不知道时为空串
}
