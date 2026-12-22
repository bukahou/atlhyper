package model

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// PlanFacts 三件事分开说，⛔ 不互相代替：指令执行没有（凭什么知道的）、指标达标没有、事件的恢复能不能算它的作用。
// 由方案的步骤推出，页面、时间线、给模型的文字与复盘都按它说
type PlanFacts struct {
	Execution string `json:"execution"` // 改动的指令 PlanExec*；还没批准、只读的为空串
	Criteria  string `json:"criteria"`  // PlanCriteria*；没到观察那一步、只读的为空串
	Rollback  string `json:"rollback"`  // 改回去的指令 PlanExec*；没改回去过为空串
	Recovery  string `json:"recovery"`  // PlanRecovery*；不挂事件、没执行、只读、读不到事件的为空串
}

// 一条指令执行没有、凭什么知道的
const (
	PlanExecPending      = "pending"       // 还没有结果
	PlanExecConfirmed    = "confirmed"     // Agent 回报执行成功
	PlanExecObserved     = "observed"      // 没有回执，但看到了下发之后新起的 Pod（重启）
	PlanExecCurrentValue = "current_value" // 没有回执，只看到对象现值与它要设的相同（可能是别处改成的）
	PlanExecUnknown      = "unknown"       // 没有回执，不知道执行没有
	PlanExecConflicting  = "conflicting"   // 两份相反的回执
	PlanExecNotExecuted  = "not_executed"  // 没有执行：Agent 回报失败、没被取走、没下发、撤回了
	PlanExecVerified     = "verified"      // 有人核实：实际生效了
	PlanExecVerifiedNot  = "verified_not"  // 有人核实：实际没生效
)

// PlanExecStates 全部几种（规格的枚举与它一致）
var PlanExecStates = []string{PlanExecPending, PlanExecConfirmed, PlanExecObserved, PlanExecCurrentValue, PlanExecUnknown, PlanExecConflicting, PlanExecNotExecuted, PlanExecVerified, PlanExecVerifiedNot}

// 指标达标没有
const (
	PlanCriteriaWaiting  = "waiting"  // 还在观察
	PlanCriteriaMet      = "met"      // 达标
	PlanCriteriaNotMet   = "not_met"  // 没达标
	PlanCriteriaUnjudged = "unjudged" // 没法判
)

// 挂的事件恢复了没有、能不能算它的作用
const (
	PlanRecoveryNotYet  = "not_yet"       // 事件还没恢复
	PlanRecoveryBefore  = "before_change" // 事件在改动执行完之前就恢复了：不是它的作用
	PlanRecoveryAfter   = "after_change"  // 知道改动执行过、指标也达标，事件在那之后恢复：可以算它的作用
	PlanRecoveryUnclear = "unclear"       // 事件恢复了，说不清是不是它的作用：执行没有不确定、没达标、改回去了、或事件是失联关闭的
)

// executionKnown 知道这条指令执行过
func executionKnown(state string) bool {
	return state == PlanExecConfirmed || state == PlanExecObserved || state == PlanExecVerified
}

// FillFacts 按步骤填三件事；r 是挂的事件现在恢复了没有（nil = 不挂事件、或读不到）
func (p *ActionPlan) FillFacts(r *aiops.IncidentRecovery) {
	p.Facts = PlanFacts{}
	if p.Change.IsReadOnly() || !slices.ContainsFunc(p.Steps, func(st PlanStep) bool { return st.Status == PlanExecuting }) {
		return
	}
	var changedAt time.Time
	p.Facts.Execution, p.Facts.Rollback, changedAt = p.commandStates()
	p.Facts.Criteria = p.criteriaState()
	if r == nil || p.Facts.Execution == PlanExecNotExecuted || p.Facts.Execution == PlanExecVerifiedNot {
		return
	}
	p.Facts.Recovery = p.recoveryState(*r, changedAt)
}

// commandStates 改动与改回去的两条指令各执行没有；changedAt 是知道执行完的时刻（进观察那一步）
func (p *ActionPlan) commandStates() (change, rollback string, changedAt time.Time) {
	rollbacks := map[string]bool{} // 改回去的指令号
	verifying := &change           // 待核实说的是哪一条
	for _, st := range p.Steps {
		of := &change
		if rollbacks[st.CommandID] {
			of = &rollback
		}
		switch {
		case PlanVerificationStep(st.Code):
			*verifying = PlanExecVerifiedNot
			if st.Code == PlanCodeVerifiedEffective {
				*verifying = PlanExecVerified
			}
		case PlanReceiptStep(st.Code):
			*of, verifying = receiptState(st.Code), of
		case st.Status == PlanExecuting:
			change = PlanExecPending
		case st.Status == PlanWithdrawn:
			change = PlanExecNotExecuted
		case st.Status == PlanWatching && !PlanWatchMarker(st.Code):
			change = PlanExecUnknown
			if st.CommandID != "" && st.Code != PlanCodeResultUnknown {
				change = PlanExecConfirmed
			}
			changedAt, _ = time.Parse(time.RFC3339, st.At)
		case st.Status == PlanRollingBack:
			rollback = PlanExecPending
			if st.CommandID != "" {
				rollbacks[st.CommandID] = true
			}
		case st.Status == PlanRolledBack && st.Code == "":
			rollback = PlanExecCurrentValue
			if st.CommandID != "" {
				rollback = PlanExecConfirmed
			}
		case st.Status == PlanRollbackFailed:
			rollback = PlanExecNotExecuted
		case st.Status == PlanFailed && rollback != "":
			rollback = PlanExecNotExecuted // 停在下发之前
			if st.Code == PlanCodeResumeUnverified || p.NeedsVerification == PlanVerifyRollbackUnknown {
				rollback, verifying = PlanExecUnknown, &rollback
			}
		case st.Status == PlanFailed && st.CommandID != "":
			change = PlanExecNotExecuted
		case st.Status == PlanFailed && change == PlanExecPending:
			change = PlanExecUnknown
		}
	}
	if change == PlanExecUnknown {
		switch {
		case p.ConfirmedBy == PlanConfirmedByReceipt:
			change = PlanExecConfirmed
		case p.ConfirmedBy == PlanConfirmedByCurrentValue:
			change = PlanExecCurrentValue
		case p.Status == PlanSucceeded && p.Change.Kind == ChangeRestart:
			change = PlanExecObserved // 没有回执的重启，看到了新起的 Pod 才算达标
		}
	}
	return change, rollback, changedAt
}

func receiptState(code string) string {
	switch code {
	case PlanCodeLateSuccess, PlanCodeLateRollbackSuccess:
		return PlanExecConfirmed
	case PlanCodeConflictingReceipts:
		return PlanExecConflicting
	}
	return PlanExecNotExecuted
}

// criteriaNotMet 记失败而指标没达标的几种说明代码
var criteriaNotMet = []string{PlanCodeCriteriaNotMet, PlanCodeResultUnverified, PlanCodeRollbackManaged, PlanCodeIncidentReopened}

func (p *ActionPlan) criteriaState() string {
	watched := slices.ContainsFunc(p.Steps, func(st PlanStep) bool { return st.Status == PlanWatching })
	st := p.ConclusionStep()
	switch {
	case slices.ContainsFunc(p.Steps, func(st PlanStep) bool { return st.Status == PlanRollingBack }):
		return PlanCriteriaNotMet
	case !watched || st == nil:
		return ""
	case PlanIsOpen(p.Status):
		return PlanCriteriaWaiting
	case p.Status == PlanSucceeded || st.Code == PlanCodeRestartUnconfirmed:
		return PlanCriteriaMet
	case slices.Contains(criteriaNotMet, st.Code):
		return PlanCriteriaNotMet
	case st.CommandID != "": // 观察中才收到没执行的回执：没有往下判
		return ""
	}
	return PlanCriteriaUnjudged
}

func (p *ActionPlan) recoveryState(r aiops.IncidentRecovery, changedAt time.Time) string {
	before := slices.ContainsFunc(p.ApprovalGaps, func(g PlanNeedGap) bool { return g.Need == PlanNeedIncidentOpen && !g.Unverified }) ||
		slices.ContainsFunc(p.Steps, func(st PlanStep) bool { return st.Code == PlanCodeRecoveredAfterTaken })
	switch {
	case r.Lost:
		return PlanRecoveryUnclear
	case !r.Recovered:
		return PlanRecoveryNotYet
	case before || (!changedAt.IsZero() && !r.End.IsZero() && r.End.Before(changedAt)):
		return PlanRecoveryBefore
	case executionKnown(p.Facts.Execution) && p.Facts.Criteria == PlanCriteriaMet && p.Facts.Rollback == "":
		return PlanRecoveryAfter
	}
	return PlanRecoveryUnclear
}

// 三件事写成短句（给模型看；页面按码取中日文）
var (
	planExecTexts = map[string]string{
		PlanExecPending:      "还没有结果",
		PlanExecConfirmed:    "Agent 回报执行成功",
		PlanExecObserved:     "没有执行回执，但看到了下发之后新起的 Pod",
		PlanExecCurrentValue: "没有执行回执，只看到对象现值与它要设的相同（也可能是别处改成了同样的值）",
		PlanExecUnknown:      "没有执行回执，不知道执行没有",
		PlanExecConflicting:  "收到两份相反的回执，不知道执行没有",
		PlanExecNotExecuted:  "没有执行",
		PlanExecVerified:     "有人核实过，实际生效了",
		PlanExecVerifiedNot:  "有人核实过，实际没生效",
	}
	planCriteriaTexts = map[string]string{
		PlanCriteriaWaiting:  "还在观察",
		PlanCriteriaMet:      "达标",
		PlanCriteriaNotMet:   "没达标",
		PlanCriteriaUnjudged: "没法判",
	}
	planRecoveryTexts = map[string]string{
		PlanRecoveryNotYet:  "事件还没恢复",
		PlanRecoveryBefore:  "事件在改动执行完之前就恢复了，不是它的作用",
		PlanRecoveryAfter:   "事件在改动执行、指标达标的这段时间里恢复，可以算它的作用",
		PlanRecoveryUnclear: "事件恢复了，但说不清是不是它的作用",
	}
)

// PlanExecText 一条指令执行没有的说法
func PlanExecText(state string) string { return planExecTexts[state] }

// Text 三件事写成一行；没执行过的为空串
func (f PlanFacts) Text() string {
	if f.Execution == "" {
		return ""
	}
	out := "指令：" + planExecTexts[f.Execution]
	if t := planCriteriaTexts[f.Criteria]; t != "" {
		out += "；指标：" + t
	}
	if t := planExecTexts[f.Rollback]; t != "" {
		out += "；改回去的指令：" + t
	}
	if t := planRecoveryTexts[f.Recovery]; t != "" {
		out += "；恢复：" + t
	}
	return out
}
