// incident_recovery.go 事件的恢复：恢复观察到什么时候、服务实际恢复的时刻、出过问题的各段，与怎么关闭的。

package aiops

import "time"

// IncidentClearing 风险已回落、正在确认：从哪一刻降到门槛以下、保持到哪一刻没回升就进入恢复观察、出接口时还要等几秒
type IncidentClearing struct {
	Since            time.Time `json:"since"`
	ConfirmAt        time.Time `json:"confirmAt"`
	RemainingSeconds int64     `json:"remainingSeconds"`
}

// IncidentActualRecovery 服务实际恢复：主体对象再次就绪的时刻（快照里对象自己的就绪条件给的，落在这一轮异常期间才算）
type IncidentActualRecovery struct {
	At *time.Time `json:"at"` // 拿不到为 null（原因见 UnknownReason）
	// Basis 时刻从哪来：pod_ready（Pod 就绪）/ pods_ready（工作负载名下的 Pod 都就绪，取最后一个就绪的）/
	// probe_ok（探测开的事件：失败之后第一次打得开的那次探测）；拿不到为空串
	Basis string `json:"basis"`
	// UnknownReason 拿不到时为什么：no_ready_state（这类主体没有就绪状态可看：服务、入口、日志……）/
	// not_observed（有就绪状态，但没看到它在这一轮里重新就绪）/ lost（失联关闭，期间没有一直看着它）；拿到了为空串
	UnknownReason string `json:"unknownReason"`
	// RiskFellAt 风险回落的时刻（事件的时长算到这一刻）：拿不到服务恢复时页面改说这个；失联关闭的没有
	RiskFellAt *time.Time `json:"riskFellAt"`
}

// 服务恢复的时刻为什么拿不到
const (
	RecoveryUnknownNoReadyState = "no_ready_state"
	RecoveryUnknownNotObserved  = "not_observed"
	RecoveryUnknownLost         = "lost"
)

// 服务实际恢复的时刻从哪来
const (
	ActualRecoveryPodReady  = "pod_ready"
	ActualRecoveryPodsReady = "pods_ready"
	ActualRecoveryProbeOK   = "probe_ok" // 入口一类（探测开的）事件：失败之后第一次打得开的那次探测
)

// NewIncidentClearing 按回落时刻、确认到期的时刻与现在组装（还要等的秒数不小于 0）
func NewIncidentClearing(since, confirmAt, now time.Time) *IncidentClearing {
	return &IncidentClearing{Since: since, ConfirmAt: confirmAt, RemainingSeconds: max(0, int64(confirmAt.Sub(now).Seconds()))}
}

// IncidentEpisodes 事件实际出问题的情况：开始与每次复发各起一段，进入恢复观察止一段
type IncidentEpisodes struct {
	// LastActiveAt 最近一次出问题的时刻：最后一次复发，没复发过为开始时刻（列表默认按它排）
	LastActiveAt time.Time `json:"lastActiveAt"`
	// ActiveSeconds 各段出问题的时长相加（不含两段之间已恢复的时间）；还在异常中的那段算到现在。EndUnknown 时为 0（不给数）
	ActiveSeconds int64 `json:"activeSeconds"`
	// EndedAt 最后一段坏到哪一刻为止；还没好、不知道何时结束的为 null
	EndedAt *time.Time `json:"endedAt"`
	// EndUnknown 因失联关闭（ClosedLost）：关闭时刻不是异常结束的时刻，不知道何时结束，出问题的时长不给数
	EndUnknown bool `json:"endUnknown"`
	// Episodes 几段（= 复发次数 + 1）
	Episodes int `json:"episodes"`
	// RoundStartedAt 这一轮的起点：从最后一段往前，与上一段的恢复相隔不到 model.IncidentRecurWithinSeconds 的几段算同一轮
	// （incident.RoundStart）；没复发过为开始时刻。判断「什么时候开始、哪些变更在它之前」按它
	RoundStartedAt time.Time `json:"roundStartedAt"`
	// RoundFirstEpisode 这一轮从第几段起（从 1 算，到最后一段为止）；没复发过为 1
	RoundFirstEpisode int `json:"roundFirstEpisode"`
}

// BeforeRound t（如一份调查结论的时刻）早于这一轮的起点：是上一轮的事，不能拿来解释这一轮。这一轮的起点不知道时为 false
func (e IncidentEpisodes) BeforeRound(t time.Time) bool {
	return !e.RoundStartedAt.IsZero() && t.Before(e.RoundStartedAt)
}

// IncidentSegment 事件出问题的一段：从什么时候开始、什么时候进入恢复观察（还在异常中为 nil）
type IncidentSegment struct {
	StartedAt time.Time
	EndedAt   *time.Time
	// RecoveredAt 这一段之后进入恢复观察的时刻（状态机判「再出问题算不算同一起」从这一刻量）；没记下为 nil。
	// EndedAt 是异常结束（风险回落）的时刻，早于它一个确认期
	RecoveredAt *time.Time
}

// IncidentPlanRecovery 没人认领、按方案恢复的事件：达标的方案几份、哪些人批准的（按批准先后去重）、有没有 AtlHyper 按白名单自己执行的
type IncidentPlanRecovery struct {
	Plans      int      `json:"plans"`
	ApprovedBy []string `json:"approvedBy"`
	Auto       bool     `json:"auto"`
	// Unclear 达标的方案里几份说不清是不是它让事件恢复的（Plans 里已含；plan_unclear 时全部都是）
	Unclear int `json:"unclear"`
}

// 事件的关闭原因（aiops_incidents.close_reason）；未关闭为空串
const (
	CloseReasonRecovered = "recovered" // 恢复观察期满
	CloseReasonStale     = "stale"     // 失联：主体长时间没有被评估（对象已删除或 Agent 断连）
	CloseReasonNewUsual  = "new_usual" // 「持续变差」一直没回来，人认作了新的平时（不是恢复）
)
