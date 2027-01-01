package actions

import (
	"encoding/json"
	"fmt"
	"slices"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// NoteLateReceipt 见 database.PlanReceiptRule：方案已有结论之后才到的回执、或同一条指令报了相反的结果，补一步（状态不变）并记进事件时间线；
// 与结论相反的标待核实。⛔ 不改原结论、不重新执行
func NoteLateReceipt(r database.PlanReceipt) (database.PlanReceiptNote, error) {
	code, verify := lateReceiptCode(r.Plan.Status, r.Steps, r)
	if code == "" {
		return database.PlanReceiptNote{}, nil
	}
	if changeKindOf(r.Plan) == model.ChangeCaptureProfile {
		verify = "" // 只读，没有改过东西，没什么要核实的
	}
	note := database.PlanReceiptNote{NeedsVerification: verify,
		Step: database.ActionPlanStep{Status: r.Plan.Status, Actor: actorSystem, Code: code}}
	if r.Plan.IncidentID == "" {
		return note, nil
	}
	detail, err := json.Marshal(aiops.PlanStepDetail{PlanID: r.Plan.ID, Change: changeKindOf(r.Plan), Code: code})
	if err != nil {
		return database.PlanReceiptNote{}, fmt.Errorf("序列化时间线详情: %w", err)
	}
	note.Timeline = &database.AIOpsIncidentTimeline{IncidentID: r.Plan.IncidentID, EventType: aiops.TimelinePlanReceipt, EntityKey: r.Plan.TargetKey, Detail: string(detail)}
	return note, nil
}

// 方案的结论按「改动执行了没有、改回去了没有」怎么说的
var (
	// saysChanged 结论把改动当成做成了的（达标保留、已改回原值）
	saysChanged = []string{model.PlanSucceeded, model.PlanRolledBack}
	// saysNotExecuted 结论说改动没执行、或查不清而停下的
	saysNotExecuted = []string{model.PlanCodeCommandFailed, model.PlanCodeResumeUnverified, model.PlanCodeResumeManaged, model.PlanCodeNotDelivered, model.PlanCodeNotIssued}
	// receiptFailures 指令失败时那一步记的说明代码
	receiptFailures = []string{model.PlanCodeCommandFailed, model.PlanCodeTargetReplaced, model.PlanCodeTargetChanged}
)

// lateReceiptCode 这份回执要不要补记：返回那一步的说明代码与待核实的原因，不用补时 code 为空串。
// 不用补的：这条指令不是方案下发的、方案还没有结论（由观察循环按历史处理）、已经补过、或方案的步骤里已经写着同样的结果。
// 同一条指令报了相反的结果时，不论有没有结论都补
func lateReceiptCode(status string, steps []database.ActionPlanStep, r database.PlanReceipt) (code, verify string) {
	issued := slices.IndexFunc(steps, func(st database.ActionPlanStep) bool {
		return st.CommandID == r.CommandID && (st.Status == model.PlanExecuting || st.Status == model.PlanRollingBack)
	})
	if issued < 0 {
		return "", ""
	}
	after := steps[issued+1:]
	if r.Conflict {
		return model.PlanCodeConflictingReceipts, model.PlanVerifyConflicting
	}
	if model.PlanIsOpen(status) {
		return "", ""
	}
	known := func(st database.ActionPlanStep) bool {
		return st.CommandID == r.CommandID && model.PlanReceiptStep(st.Code)
	}
	contradicts := false
	switch rollback := steps[issued].Status == model.PlanRollingBack; {
	case rollback && r.Success:
		code, contradicts = model.PlanCodeLateRollbackSuccess, status != model.PlanRolledBack
		known = orStep(known, func(st database.ActionPlanStep) bool {
			return st.CommandID == r.CommandID && st.Status == model.PlanRolledBack
		})
	case rollback:
		code, contradicts = model.PlanCodeLateRollbackFailure, status == model.PlanRolledBack
		known = orStep(known, func(st database.ActionPlanStep) bool {
			return st.CommandID == r.CommandID && slices.Contains(receiptFailures, st.Code)
		})
	case r.Success:
		code = model.PlanCodeLateSuccess
		contradicts = status == model.PlanWithdrawn || (status == model.PlanFailed && slices.ContainsFunc(after, func(st database.ActionPlanStep) bool {
			return st.Status == model.PlanFailed && slices.Contains(saysNotExecuted, st.Code)
		}))
		known = orStep(known, func(st database.ActionPlanStep) bool {
			return st.ConfirmedBy == model.PlanConfirmedByReceipt ||
				(st.CommandID == r.CommandID && st.Status == model.PlanWatching && (st.Code == "" || st.Code == model.PlanCodeResumed)) ||
				(st.CommandID == r.CommandID && st.Status == model.PlanSucceeded) // 抓剖析：没有观察
		})
	default:
		code, contradicts = model.PlanCodeLateFailure, slices.Contains(saysChanged, status) || status == model.PlanRollbackFailed
		known = orStep(known, func(st database.ActionPlanStep) bool {
			return st.CommandID == r.CommandID && st.Status == model.PlanFailed && !slices.Contains([]string{model.PlanCodeNotDelivered, model.PlanCodeNotIssued}, st.Code)
		})
	}
	if slices.ContainsFunc(after, known) {
		return "", ""
	}
	if contradicts {
		verify = model.PlanVerifyContradicted
	}
	return code, verify
}

func orStep(a, b func(database.ActionPlanStep) bool) func(database.ActionPlanStep) bool {
	return func(st database.ActionPlanStep) bool { return a(st) || b(st) }
}
