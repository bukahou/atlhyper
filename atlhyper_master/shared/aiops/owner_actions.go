package aiops

// OwnerManagePermission 认领、转交、放手要的权限（与网关的 incident.manage 同一个名字）
const OwnerManagePermission = "incident.manage"

// 处理人那一栏的动作
const (
	OwnerActionClaim   = "claim"   // 我来处理（被转交、等接手时点它算接手）
	OwnerActionHandoff = "handoff" // 转交
	OwnerActionRelease = "release" // 放手
)

// IncidentOwnerAction 看的人在处理人那一栏能做的一个动作（页面照着出按钮）
type IncidentOwnerAction struct {
	Kind string `json:"kind"` // OwnerActionClaim / OwnerActionHandoff / OwnerActionRelease
	// Primary 推荐的那一个（没人认领、或转交给自己还在等接手时的「我来处理」；计划内的中断没人认领时不推荐，不需要认领）
	Primary bool `json:"primary"`
	// Locked 看的人没有权限：页面出带锁的按钮，Permission 是要的权限（不锁时为 nil）
	Locked     bool    `json:"locked"`
	Permission *string `json:"permission"`
}

// OwnerActionsFor 看的人对这起事件能做的处理人动作：只有进行中（警告、事件中）的事件有；
// 没有 incident.manage 时给带锁的「我来处理」「转交」；自己在处理（不是在等接手）时不给「我来处理」；有处理人时才有「放手」。
// owner 是按看的人填过 Mine 的（ForViewer 之后）；planned = 现在按计划内的中断算。没有动作时返回空切片
func OwnerActionsFor(state EntityState, owner *IncidentOwner, planned, canManage bool) []IncidentOwnerAction {
	out := []IncidentOwnerAction{}
	if !liveState(state) {
		return out
	}
	if !canManage {
		need := OwnerManagePermission
		return append(out,
			IncidentOwnerAction{Kind: OwnerActionClaim, Locked: true, Permission: &need},
			IncidentOwnerAction{Kind: OwnerActionHandoff, Locked: true, Permission: &need})
	}
	if owner == nil || !owner.Mine || owner.Awaiting {
		out = append(out, IncidentOwnerAction{Kind: OwnerActionClaim, Primary: (owner == nil && !planned) || (owner != nil && owner.Mine && owner.Awaiting)})
	}
	out = append(out, IncidentOwnerAction{Kind: OwnerActionHandoff})
	if owner != nil {
		out = append(out, IncidentOwnerAction{Kind: OwnerActionRelease})
	}
	return out
}
