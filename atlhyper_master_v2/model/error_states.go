package model

import "time"

// 一种错误在这段时间里的状态
const (
	ErrorStateNew     = "new"     // 第一次出现在这段时间最近的 ErrorFreshHours 小时里
	ErrorStateBack    = "back"    // 以前出现过，之后连续 ErrorQuietHours 小时没有，最近 ErrorFreshHours 小时里又有
	ErrorStateRising  = "rising"  // 这段时间的次数 ≥ 过去几天同一时段平均的 ErrorRisingFactor 倍
	ErrorStateOngoing = "ongoing" // 其余
	ErrorStateKnown   = "known"   // 有人标了已知（再变多时照样是 rising）
)

// ErrorStates 状态的全部取值（与规格的 ErrorGroupState 一致，测试核对）
var ErrorStates = []string{ErrorStateNew, ErrorStateBack, ErrorStateRising, ErrorStateOngoing, ErrorStateKnown}

// 判断用的参数（随接口下发，页面按它写说明）
const (
	ErrorFreshHours    = 24  // 新出现、又出现：只算最近多少小时里的
	ErrorQuietHours    = 24  // 又出现：之前连续多少小时没有
	ErrorRisingFactor  = 3.0 // 变多：是过去同一时段平均的几倍
	ErrorBaselineDays  = 7   // 过去几天的同一时段
	ErrorRetentionDays = 90  // 种类与回合在库里留多久（最近一次 / 结束早于这些天的删掉）
)

// ErrorBaselineMaxWindow 超过一天的时间范围不比「同一时段」（几天前的同一段已经重叠），这时不判「变多」
const ErrorBaselineMaxWindow = 24 * time.Hour

// ErrorGroupRules 状态怎么判（页面写说明用）
type ErrorGroupRules struct {
	// FreshHours 新出现、又出现只看最近多少小时（选的时间更短时，就是这段时间）
	FreshHours   int     `json:"freshHours"`
	QuietHours   int     `json:"quietHours"`
	RisingFactor float64 `json:"risingFactor"`
	BaselineDays int     `json:"baselineDays"`
	// RisingApplies 这段时间能不能比「同一时段」（超过一天时不能，也就不判变多）
	RisingApplies bool `json:"risingApplies"`
}
