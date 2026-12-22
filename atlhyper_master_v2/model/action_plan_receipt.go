package model

// 方案已有结论之后才到的执行回执（Agent 断开过、主控当时没存下）：补一步（状态不变）并记进事件时间线，同一条只补一次。
// 与结论相反的标待核实，⛔ 不改原结论、不重新执行

// 补的那一步的说明代码
const (
	PlanCodeLateSuccess         = "late_success"          // 改动的那条指令：后来才收到执行成功
	PlanCodeLateFailure         = "late_failure"          // 改动的那条指令：后来才收到执行失败
	PlanCodeLateRollbackSuccess = "late_rollback_success" // 改回去的那条指令：后来才收到执行成功
	PlanCodeLateRollbackFailure = "late_rollback_failure" // 改回去的那条指令：后来才收到执行失败
	// PlanCodeConflictingReceipts 同一条指令先后回报了相反的结果：指令历史里两条都留着，以先存下的为准
	PlanCodeConflictingReceipts = "conflicting_receipts"
)

// 待核实的原因（ActionPlan.NeedsVerification）
const (
	PlanVerifyContradicted = "receipt_contradicts" // 后来到的回执与结论相反
	PlanVerifyConflicting  = "conflicting_receipts"
)

// PlanReceiptStep 这一步是不是补记的回执：状态与上一步相同，不是新的结论，也不是又执行了一次
func PlanReceiptStep(code string) bool {
	switch code {
	case PlanCodeLateSuccess, PlanCodeLateFailure, PlanCodeLateRollbackSuccess, PlanCodeLateRollbackFailure, PlanCodeConflictingReceipts:
		return true
	}
	return false
}

// ConclusionStep 方案现在这个状态是哪一步定下的（跳过之后补记的回执）；没有步骤时为 nil
func (p *ActionPlan) ConclusionStep() *PlanStep {
	for i := len(p.Steps) - 1; i >= 0; i-- {
		if !PlanReceiptStep(p.Steps[i].Code) {
			return &p.Steps[i]
		}
	}
	return nil
}
