// investigation_skip.go 复发时没有重新自动调查的原因，与每天上限按什么算。

package aiops

import (
	"time"
)

// 复发时没有重新自动调查的原因（InvestigationSkip.Reason）
const (
	InvestigationSkipInterval = "interval"  // 距上次自动调查不到 AfterSeconds
	InvestigationSkipDailyCap = "daily_cap" // 24 小时内已自动调查 PerDay 次
	// InvestigationSkipGrouped 这一起与同一条检测同一时刻触发的另外几起归成了一组，只自动调查代表那一起（GroupIncidentID）
	InvestigationSkipGrouped = "grouped"
	// InvestigationSkipBudget 调用前额度已用完（后台分析的，或后台分析做完后深度分析的），没有调用；用完的是哪一项在 Budget。
	// 同一起事件、同一个用途只记一次
	InvestigationSkipBudget = "budget"
	// InvestigationSkipTestTool 这起事件的主体在测试工具名单的命名空间里：照常检测、照常开事件，但不自动调查（人可以手动调查）
	InvestigationSkipTestTool = "test_tool"
	// InvestigationSkipSameTrigger 同一起事件、同一种触发（开立 / 升级，在 Trigger）不久前刚自动调查过（LastAt，间隔 AfterSeconds 内），
	// 这次不重复查。同一起、同一种触发在一个间隔里只记一条
	InvestigationSkipSameTrigger = "same_trigger"
	// InvestigationSkipLinked 这一起按依赖路径归到了源头（RootIncidentID）下：调查与复盘见源头，不另外自动调查（人可以手动调查）
	InvestigationSkipLinked = "linked"
	// InvestigationSkipWeakSignal 开立时只有一个弱信号（低流量服务的一次失败这一类）：开立时不自动调查，升级时照常查（人可以手动调查）
	InvestigationSkipWeakSignal = "weak_signal"
	// InvestigationSkipQuickRecovery 自动深度分析先等了 WaitSeconds，到时风险已回落、累计异常 ActiveSeconds 不到 LimitSeconds
	// （很快自己恢复）：没有自动做深度分析（摘要照常；人可以手动深入调查）
	InvestigationSkipQuickRecovery = "quick_recovery"
	// InvestigationSkipExpected 这一起是计划内的中断：不自动调查，转成正常故障后照平时的规则（人可以手动调查）
	InvestigationSkipExpected = "expected"
	// InvestigationSkipFreshConclusion 上一份深度分析（LastAt，把握 ConfidencePct）之后没有新的情况：这次触发（Trigger）沿用它，
	// 没有再自动做一遍（人可以手动深入调查；什么算新的情况、摘要做不做见 investigation/fresh_conclusion_gate.go）。同一起、同一种触发只记一条
	InvestigationSkipFreshConclusion = "fresh_conclusion"
	// InvestigationSkipQueue* 自动深度分析排过队（同时查的起数有上限），轮到时已不该查，没有开始、没有调模型（人可以手动深入调查）：
	// AutoOff 档位已是「只看」（或读不到档位）；NotDue 自动触发的条件已不满足（改成手动、不在定时窗口、门槛改高或关了、读不到设置）；Closed 事件已关闭
	InvestigationSkipQueueAutoOff = "queue_auto_off"
	InvestigationSkipQueueNotDue  = "queue_not_due"
	InvestigationSkipQueueClosed  = "queue_closed"
)

// InvestigationSkip 复发时没有重新自动调查那一条：为什么、上次自动调查在几点、当时的间隔与上限（结构化，读回时不解析文字）
type InvestigationSkip struct {
	Reason string    `json:"reason"`
	LastAt time.Time `json:"lastAt"` // 上次自动调查的时刻
	Runs   int       `json:"runs"`   // 24 小时内已自动调查几次
	// AfterSeconds / PerDay 当时的间隔与上限（之后改了参数，记录照旧读得通）
	AfterSeconds int `json:"afterSeconds"`
	PerDay       int `json:"perDay"`
	// Scope 次数按什么算：空 = 这一起事件；subject = 同一个对象、同一条检测（跨事件算，新开的一起用）
	Scope string `json:"scope,omitempty"`
	// GroupIncidentID / GroupSize reason = grouped：调查在哪一起（组的代表）、组里一共几起
	GroupIncidentID string `json:"groupIncidentId,omitempty"`
	GroupSize       int    `json:"groupSize,omitempty"`
	// GroupKind reason = grouped：哪一种组（model.CoGroupKind*）；旧记录没有，按同一时刻那一种写
	GroupKind string `json:"groupKind,omitempty"`
	// Budget reason = budget：哪个用途、每天还是每月、哪一项用完、什么时候恢复
	Budget *BudgetExhaustion `json:"budget,omitempty"`
	// ConfidencePct / LastTokens reason = fresh_conclusion：沿用的那份结论对根因的把握（百分数）、那一次用了多少 token（输入 + 输出）
	ConfidencePct int `json:"confidencePct,omitempty"`
	LastTokens    int `json:"lastTokens,omitempty"`
	// Trigger reason = same_trigger / fresh_conclusion：被挡下的是哪一种触发（incident_created / state_escalated / severity_raised）
	Trigger string `json:"trigger,omitempty"`
	// RootIncidentID reason = linked：归到的源头（调查与复盘在它那里）
	RootIncidentID string `json:"rootIncidentId,omitempty"`
	// WaitSeconds / LimitSeconds / ActiveSeconds reason = quick_recovery：开立后等了多久、累计异常不到多少算很快、到时的累计异常（秒）
	WaitSeconds   int   `json:"waitSeconds,omitempty"`
	LimitSeconds  int   `json:"limitSeconds,omitempty"`
	ActiveSeconds int64 `json:"activeSeconds,omitempty"`
}

// BudgetExhaustion 额度用完了：哪个用途、哪个周期（budget.Period*）、哪一项（budget.Limit*）、什么时候恢复
type BudgetExhaustion struct {
	Role     string    `json:"role"`
	Period   string    `json:"period"`
	Limit    string    `json:"limit"`
	ResetsAt time.Time `json:"resetsAt"`
}

// InvestigationScopeSubject 每天上限按同一个对象、同一条检测算（跨事件）
const InvestigationScopeSubject = "subject"
