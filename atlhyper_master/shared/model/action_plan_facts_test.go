package model

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 三件事各按自己的依据说：指令看回执、指标看观察的结论、恢复看先后；没有回执的不当成执行过，也就不算它让事件恢复的
func TestPlanFacts(t *testing.T) {
	at := func(min int) string {
		return time.Date(2026, 12, 1, 5, min, 0, 0, time.UTC).Format(time.RFC3339)
	}
	step := func(min int, status, cmd, code string) PlanStep {
		return PlanStep{At: at(min), Status: status, CommandID: cmd, Code: code}
	}
	started := time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC)
	recoveredAt := func(min int) *aiops.IncidentRecovery {
		return &aiops.IncidentRecovery{Recovered: true, End: started.Add(time.Hour + time.Duration(min)*time.Minute)}
	}
	approved := step(0, PlanExecuting, "c1", "")
	ok, unknown := step(1, PlanWatching, "c1", ""), step(1, PlanWatching, "c1", PlanCodeResultUnknown)
	met := step(11, PlanSucceeded, "", PlanCodeCriteriaMet)
	rolling := step(11, PlanRollingBack, "c2", PlanCodeCriteriaNotMet)
	for name, tc := range map[string]struct {
		kind, status, confirmedBy, needs string
		steps                            []PlanStep
		recovery                         *aiops.IncidentRecovery
		want                             PlanFacts
	}{
		"待批准": {steps: []PlanStep{step(0, PlanProposed, "", "")}, status: PlanProposed, want: PlanFacts{}},
		"只读的": {kind: ChangeCaptureProfile, steps: []PlanStep{approved, step(1, PlanSucceeded, "c1", PlanCodeProfileCaptured)}, status: PlanSucceeded, want: PlanFacts{}},
		"等结果": {steps: []PlanStep{approved}, status: PlanExecuting, recovery: &aiops.IncidentRecovery{}, want: PlanFacts{Execution: PlanExecPending, Recovery: PlanRecoveryNotYet}},
		"有回执、达标、之后恢复": {steps: []PlanStep{approved, ok, met}, status: PlanSucceeded, confirmedBy: PlanConfirmedByReceipt, recovery: recoveredAt(5),
			want: PlanFacts{Execution: PlanExecConfirmed, Criteria: PlanCriteriaMet, Recovery: PlanRecoveryAfter}},
		"有回执、达标、执行之前就恢复了": {steps: []PlanStep{approved, ok, met}, status: PlanSucceeded, confirmedBy: PlanConfirmedByReceipt, recovery: recoveredAt(0),
			want: PlanFacts{Execution: PlanExecConfirmed, Criteria: PlanCriteriaMet, Recovery: PlanRecoveryBefore}},
		"没有回执、现值相同、达标": {steps: []PlanStep{approved, unknown, met}, status: PlanSucceeded, confirmedBy: PlanConfirmedByCurrentValue, recovery: recoveredAt(5),
			want: PlanFacts{Execution: PlanExecCurrentValue, Criteria: PlanCriteriaMet, Recovery: PlanRecoveryUnclear}},
		"重启没有回执、看到新 Pod": {kind: ChangeRestart, steps: []PlanStep{approved, unknown, met}, status: PlanSucceeded, recovery: recoveredAt(5),
			want: PlanFacts{Execution: PlanExecObserved, Criteria: PlanCriteriaMet, Recovery: PlanRecoveryAfter}},
		"没有回执、没达标": {steps: []PlanStep{approved, unknown, step(11, PlanFailed, "", PlanCodeResultUnverified)}, status: PlanFailed, needs: PlanVerifyResultUnknown, recovery: recoveredAt(20),
			want: PlanFacts{Execution: PlanExecUnknown, Criteria: PlanCriteriaNotMet, Recovery: PlanRecoveryUnclear}},
		"核实过：没生效": {steps: []PlanStep{approved, unknown, step(11, PlanFailed, "", PlanCodeResultUnverified), step(30, PlanFailed, "", PlanCodeVerifiedNoEffect)}, status: PlanFailed, recovery: recoveredAt(20),
			want: PlanFacts{Execution: PlanExecVerifiedNot, Criteria: PlanCriteriaNotMet}},
		"达标之后收到失败的回执": {steps: []PlanStep{approved, unknown, met, step(12, PlanSucceeded, "c1", PlanCodeLateFailure)}, status: PlanSucceeded, confirmedBy: PlanConfirmedByCurrentValue, recovery: recoveredAt(5),
			want: PlanFacts{Execution: PlanExecNotExecuted, Criteria: PlanCriteriaMet}},
		"两份相反的回执": {steps: []PlanStep{approved, ok, step(2, PlanWatching, "c1", PlanCodeConflictingReceipts), step(11, PlanFailed, "", PlanCodeResultUnverified)}, status: PlanFailed,
			want: PlanFacts{Execution: PlanExecConflicting, Criteria: PlanCriteriaNotMet}},
		"执行失败": {steps: []PlanStep{approved, step(1, PlanFailed, "c1", PlanCodeCommandFailed)}, status: PlanFailed, recovery: recoveredAt(5), want: PlanFacts{Execution: PlanExecNotExecuted}},
		"撤回了":  {steps: []PlanStep{approved, step(1, PlanWithdrawn, "c1", PlanCodeWithdrawn)}, status: PlanWithdrawn, recovery: recoveredAt(5), want: PlanFacts{Execution: PlanExecNotExecuted}},
		"已改回、有回执": {steps: []PlanStep{approved, ok, rolling, step(12, PlanRolledBack, "c2", ""), step(22, PlanRolledBack, "", PlanCodeRollbackRecovered)}, status: PlanRolledBack, confirmedBy: PlanConfirmedByReceipt, recovery: recoveredAt(20),
			want: PlanFacts{Execution: PlanExecConfirmed, Criteria: PlanCriteriaNotMet, Rollback: PlanExecConfirmed, Recovery: PlanRecoveryUnclear}},
		"已改回、只凭现值": {steps: []PlanStep{approved, ok, rolling, step(12, PlanRolledBack, "", "")}, status: PlanRolledBack,
			want: PlanFacts{Execution: PlanExecConfirmed, Criteria: PlanCriteriaNotMet, Rollback: PlanExecCurrentValue}},
		"改回去不知道成没成": {steps: []PlanStep{approved, ok, rolling, step(25, PlanFailed, "", PlanCodeResumeUnverified)}, status: PlanFailed, needs: PlanVerifyRollbackUnknown,
			want: PlanFacts{Execution: PlanExecConfirmed, Criteria: PlanCriteriaNotMet, Rollback: PlanExecUnknown}},
		"核实过：改回去生效了": {steps: []PlanStep{approved, ok, rolling, step(25, PlanFailed, "", PlanCodeResumeUnverified), step(40, PlanFailed, "", PlanCodeVerifiedEffective)}, status: PlanFailed,
			want: PlanFacts{Execution: PlanExecConfirmed, Criteria: PlanCriteriaNotMet, Rollback: PlanExecVerified}},
		"失联关闭": {steps: []PlanStep{approved, ok, met}, status: PlanSucceeded, confirmedBy: PlanConfirmedByReceipt, recovery: &aiops.IncidentRecovery{Closed: true, Lost: true},
			want: PlanFacts{Execution: PlanExecConfirmed, Criteria: PlanCriteriaMet, Recovery: PlanRecoveryUnclear}},
	} {
		t.Run(name, func(t *testing.T) {
			kind := tc.kind
			if kind == "" {
				kind = ChangeSetResources
			}
			p := &ActionPlan{Change: PlanChange{Kind: kind}, Status: tc.status, Steps: tc.steps, ConfirmedBy: tc.confirmedBy, NeedsVerification: tc.needs}
			p.FillFacts(tc.recovery)
			if p.Facts != tc.want {
				t.Errorf("%+v，期望 %+v", p.Facts, tc.want)
			}
		})
	}
	for _, s := range PlanExecStates {
		if PlanExecText(s) == "" {
			t.Errorf("%s 要有说法", s)
		}
	}
}
