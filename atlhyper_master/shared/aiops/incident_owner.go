// incident_owner.go 事件的处理人，与认领、转交、放手那一条时间线的内容。

package aiops

import "time"

// 处理人一栏的状态（Incident.OwnerStatus）
const (
	OwnerClaimed = "claimed"
	// OwnerAwaiting 转交给了某人、对方还没点「我来处理」（已指派，等待接手）
	OwnerAwaiting      = "awaiting"
	OwnerUnclaimed     = "unclaimed"
	OwnerPlanRecovered = "plan_recovered"
	// OwnerPlanUnclear 没人认领、恢复了，有达标的方案，但不知道改动执行没有、或执行完之前就已经恢复：说不清是不是它的作用
	OwnerPlanUnclear   = "plan_unclear"
	OwnerSelfRecovered = "self_recovered"
	// OwnerLostClosed 没人认领、因失联关闭（ClosedLost）：关闭不等于恢复，不说自己恢复的
	OwnerLostClosed = "lost_closed"
	// OwnerNotNeeded 计划内的中断、没人认领：不需要认领（转成正常故障后照平时的规则）
	OwnerNotNeeded = "not_needed"
)

// IncidentOwner 事件的处理人
type IncidentOwner struct {
	UserID int64  `json:"userId"`
	Name   string `json:"name"`
	// ClaimedAt 认领 / 接手的时刻；Awaiting 时为转交的时刻
	ClaimedAt time.Time `json:"claimedAt"`
	// Awaiting 已指派给这个人（别人转交的）、对方还没点「我来处理」：还不算有人接手（页面写「已指派给某人，等待接手」）
	Awaiting bool `json:"awaiting"`
	// Mine 处理人是不是这次请求的人（网关按请求填，不存库）
	Mine bool `json:"mine"`
}

type OwnerChangeDetail struct {
	Actor string `json:"actor"`          // 谁做的
	To    string `json:"to,omitempty"`   // 转交给谁
	Note  string `json:"note,omitempty"` // 转交时的留言
	// Accepted 认领的是转交给自己、还在等接手的那一起（这一条是接手）
	Accepted bool `json:"accepted,omitempty"`
}
