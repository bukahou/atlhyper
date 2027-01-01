package actions

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/service/operations"
	"AtlHyper/model_v3/command"
)

// noAnswer 指令照常下发，等结果的一方等不到（Agent 取走之后断开）；onWait 在等的时候做的事
type noAnswer struct {
	*operations.CommandService
	onWait func()
}

func (n noAnswer) WaitCommandResult(context.Context, string, time.Duration) (*command.Result, error) {
	if n.onWait != nil {
		n.onWait()
	}
	return nil, fmt.Errorf("wait: %w", mq.ErrWaitTimeout)
}

// lostAnswer 批准一个改内存的方案，Agent 取走了、结果没回来：观察中，返回方案与指令号
func (l *linkHarness) lostAnswer(t *testing.T) (id, cmdID string) {
	t.Helper()
	var cmd *command.Command
	l.svc.cmds = noAnswer{CommandService: l.ops, onWait: func() { cmd = l.poll(t) }}
	id = l.approve(t, l.propose(t, memChange("1Gi")).ID).ID
	l.svc.wg.Wait()
	if cmd == nil {
		t.Fatal("Agent 应取到指令")
	}
	if got := l.get(t, id); got.Status != model.PlanWatching || lastStep(got).Code != model.PlanCodeResultUnknown {
		t.Fatalf("前置条件：观察中、结果没回来：%s %+v", got.Status, lastStep(got))
	}
	return id, cmd.ID
}

// concludeWith 观察期满，按快照下结论
func (l *linkHarness) concludeWith(t *testing.T, id string, available int32, memory, want string) {
	t.Helper()
	l.clock = l.clock.Add(11 * time.Minute)
	l.setSnap(takenAt(deploySnap(available, memory), l.clock, false))
	tickAndSettle(l.svc)
	l.svc.wg.Wait()
	if got := l.get(t, id); got.Status != want {
		t.Fatalf("前置条件：%s，实际 %s %+v", want, got.Status, lastStep(got))
	}
}

// receiptSteps 补记的回执那几步
func receiptSteps(p *model.ActionPlan) []string {
	out := []string{}
	for _, st := range p.Steps {
		if model.PlanReceiptStep(st.Code) {
			out = append(out, st.Status+"/"+st.Code)
		}
	}
	return out
}

func lateTimeline(kinds []string) []string {
	return slices.DeleteFunc(kinds, func(k string) bool { return !strings.HasPrefix(k, "plan_receipt/") })
}

// 方案已有结论之后才到的回执：补一步（状态不变）、时间线一条，再报也只有一条；与结论相反的标待核实；不改结论、不再下发
func TestLateReceipt_NotedOnceAfterConclusion(t *testing.T) {
	for name, tc := range map[string]struct {
		available int32
		memory    string
		status    string // 按现值下的结论
		success   bool
		code      string
		verify    string
	}{
		"达标之后收到成功":    {2, "1Gi", model.PlanSucceeded, true, model.PlanCodeLateSuccess, ""},
		"达标之后收到失败":    {2, "1Gi", model.PlanSucceeded, false, model.PlanCodeLateFailure, model.PlanVerifyContradicted},
		"别处改过，之后收到成功": {2, "2Gi", model.PlanFailed, true, model.PlanCodeLateSuccess, model.PlanVerifyResultUnknown},
		"别处改过，之后收到失败": {2, "2Gi", model.PlanFailed, false, model.PlanCodeLateFailure, model.PlanVerifyResultUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLinkHarness(t)
			id, cmdID := l.lostAnswer(t)
			l.concludeWith(t, id, tc.available, tc.memory, tc.status)
			before := l.get(t, id)
			for i := 0; i < 3; i++ {
				if code := l.report(t, command.Result{CommandID: cmdID, Success: tc.success, Error: "raw detail"}); code != 200 {
					t.Fatalf("回报：%d", code)
				}
				tickAndSettle(l.svc)
			}
			got := l.get(t, id)
			if steps := receiptSteps(got); len(steps) != 1 || steps[0] != tc.status+"/"+tc.code {
				t.Errorf("补记：%v", steps)
			}
			if got.Status != before.Status || got.NeedsVerification != tc.verify || got.ConfirmedBy != before.ConfirmedBy {
				t.Errorf("结论不变、待核实 %q：%s %q %q", tc.verify, got.Status, got.NeedsVerification, got.ConfirmedBy)
			}
			if st := got.ConclusionStep(); st == nil || st.Code != before.Steps[len(before.Steps)-1].Code {
				t.Errorf("下结论的那一步：%+v", st)
			}
			if tl := lateTimeline(l.timelineKinds(t)); len(tl) != 1 || tl[0] != "plan_receipt//"+tc.code {
				t.Errorf("时间线：%v", tl)
			}
			if cmd := l.poll(t); cmd != nil {
				t.Errorf("不再下发：%+v", cmd)
			}
		})
	}
}

// 改回去的那条指令一直没有结果、过了宽限期停下（待核实），之后才回报：成没成都只补记一步，结论与待核实不变
func TestLateReceipt_RollbackCommand(t *testing.T) {
	for name, tc := range map[string]struct {
		success bool
		code    string
	}{
		"其实成功了": {true, model.PlanCodeLateRollbackSuccess},
		"其实失败了": {false, model.PlanCodeLateRollbackFailure},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLinkHarness(t)
			id := l.approve(t, l.propose(t, memChange("1Gi")).ID).ID
			l.report(t, command.Result{CommandID: l.poll(t).ID, Success: true})
			l.svc.wg.Wait()
			var cmd *command.Command
			l.svc.cmds = noAnswer{CommandService: l.ops, onWait: func() { cmd = l.poll(t) }}
			l.concludeWith(t, id, 1, "1Gi", model.PlanRollingBack)
			if cmd == nil || cmd.ID != lastStep(l.get(t, id)).CommandID {
				t.Fatalf("改回去的指令应被取走：%+v", cmd)
			}
			l.concludeWith(t, id, 1, "1Gi", model.PlanFailed)
			l.report(t, command.Result{CommandID: cmd.ID, Success: tc.success})
			got := l.get(t, id)
			if !slices.Equal(receiptSteps(got), []string{model.PlanFailed + "/" + tc.code}) || got.NeedsVerification != model.PlanVerifyRollbackUnknown || got.ConclusionStep().Code != model.PlanCodeResumeUnverified {
				t.Errorf("%s %v %q", got.Status, receiptSteps(got), got.NeedsVerification)
			}
		})
	}
}

// 同一条指令先报成功、又报失败：历史两条都留、以先存下的为准；方案标待核实、只补一次；观察中的照常观察，不当成又执行了一次
func TestLateReceipt_ContradictoryReportsBothKept(t *testing.T) {
	for name, concluded := range map[string]bool{"观察中": false, "已达标": true} {
		t.Run(name, func(t *testing.T) {
			l := newLinkHarness(t)
			p := l.approve(t, l.propose(t, memChange("1Gi")).ID)
			cmd := l.poll(t)
			l.report(t, command.Result{CommandID: cmd.ID, Success: true})
			l.svc.wg.Wait()
			want := model.PlanWatching
			if concluded {
				l.concludeWith(t, p.ID, 2, "1Gi", model.PlanSucceeded)
				want = model.PlanSucceeded
			}
			entry := watchEntryStep(l.get(t, p.ID))
			for i := 0; i < 2; i++ {
				if code := l.report(t, command.Result{CommandID: cmd.ID, Success: false, Error: "boom", Code: command.CodeForbidden}); code != 200 {
					t.Fatalf("矛盾的回报也收下（不让 Agent 一直报）：%d", code)
				}
			}
			row := l.history(t, cmd.ID)
			if row.Status != command.StatusSuccess || storedFailure(row.ConflictResult) != command.CodeForbidden || row.ConflictAt == nil {
				t.Errorf("两条都留：%s 另一条 %q %v", row.Status, row.ConflictResult, row.ConflictAt)
			}
			got := l.get(t, p.ID)
			if got.Status != want || got.NeedsVerification != model.PlanVerifyConflicting || !slices.Equal(receiptSteps(got), []string{want + "/conflicting_receipts"}) {
				t.Errorf("%s %q %v", got.Status, got.NeedsVerification, receiptSteps(got))
			}
			if now := watchEntryStep(got); now == nil || now.At != entry.At || now.CommandID != entry.CommandID {
				t.Errorf("进观察的那一步不变：%+v", now)
			}
		})
	}
}

// beforeConclusion 按读到的情况判完、写结论之前插一段动作
type beforeConclusion struct {
	database.ActionPlanRepository
	hook func()
}

func (r *beforeConclusion) Conclude(ctx context.Context, p *database.ActionPlan, from string, step database.ActionPlanStep, rule database.PlanReceiptRule) (bool, error) {
	if from == model.PlanWatching && step.Status == model.PlanSucceeded && r.hook != nil {
		hook := r.hook
		r.hook = nil
		hook()
	}
	return r.ActionPlanRepository.Conclude(ctx, p, from, step, rule)
}

// 回执恰好在「判完」与「写结论」之间到：写结论的那个事务里补上，不漏、也不重复
func TestLateReceipt_ArrivesWhileConcluding(t *testing.T) {
	l := newLinkHarness(t)
	id, cmdID := l.lostAnswer(t)
	report := func() { l.report(t, command.Result{CommandID: cmdID, Success: true}) }
	l.svc.repo = &beforeConclusion{ActionPlanRepository: l.db.ActionPlans, hook: report}
	l.concludeWith(t, id, 2, "1Gi", model.PlanSucceeded)
	report()
	got := l.get(t, id)
	if got.ConfirmedBy != model.PlanConfirmedByCurrentValue || !slices.Equal(receiptSteps(got), []string{"succeeded/late_success"}) {
		t.Errorf("%q %v", got.ConfirmedBy, receiptSteps(got))
	}
	if tl := lateTimeline(l.timelineKinds(t)); len(tl) != 1 {
		t.Errorf("时间线：%v", tl)
	}
}

// 几份同样的回执同时到：只补一次
func TestLateReceipt_ConcurrentReportsNotedOnce(t *testing.T) {
	l := newLinkHarness(t)
	id, cmdID := l.lostAnswer(t)
	l.concludeWith(t, id, 2, "1Gi", model.PlanSucceeded)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; l.report(t, command.Result{CommandID: cmdID, Success: true}) }()
	}
	close(start)
	wg.Wait()
	if steps, tl := receiptSteps(l.get(t, id)), lateTimeline(l.timelineKinds(t)); len(steps) != 1 || len(tl) != 1 {
		t.Errorf("步骤 %v，时间线 %v", steps, tl)
	}
}

// 历史、方案、时间线在一个事务里：时间线写不进时一样都不记、回 503；好了之后再报，三处都补上
func TestLateReceipt_AllOrNothing(t *testing.T) {
	l := newLinkHarness(t)
	id, cmdID := l.lostAnswer(t)
	l.concludeWith(t, id, 2, "1Gi", model.PlanSucceeded)
	if _, err := l.db.Conn.Exec(`CREATE TRIGGER block_receipt BEFORE INSERT ON aiops_incident_timeline WHEN NEW.event_type = 'plan_receipt' BEGIN SELECT RAISE(ABORT, 'blocked'); END`); err != nil {
		t.Fatal(err)
	}
	if code := l.report(t, command.Result{CommandID: cmdID, Success: false}); code != 503 {
		t.Errorf("没存全：%d", code)
	}
	if row, got := l.history(t, cmdID), l.get(t, id); row.Status != command.StatusRunning || len(receiptSteps(got)) != 0 || got.NeedsVerification != "" {
		t.Errorf("一样都不记：%s %v %q", row.Status, receiptSteps(got), got.NeedsVerification)
	}
	if _, err := l.db.Conn.Exec(`DROP TRIGGER block_receipt`); err != nil {
		t.Fatal(err)
	}
	if code := l.report(t, command.Result{CommandID: cmdID, Success: false}); code != 200 {
		t.Errorf("好了之后：%d", code)
	}
	if row, got := l.history(t, cmdID), l.get(t, id); row.Status != command.StatusFailed || len(receiptSteps(got)) != 1 || got.NeedsVerification == "" || len(lateTimeline(l.timelineKinds(t))) != 1 {
		t.Errorf("三处都补上：%s %v %q", row.Status, receiptSteps(got), got.NeedsVerification)
	}
}

// 观察中才收到失败的回执：那条指令没改过东西，记失败、不改回去；收到成功的照常观察。都不算「结论之后」，不补记
func TestLateReceipt_FailureWhileWatchingStops(t *testing.T) {
	for name, tc := range map[string]struct {
		success      bool
		status, code string
	}{"失败": {false, model.PlanFailed, model.PlanCodeCommandFailed}, "成功": {true, model.PlanWatching, model.PlanCodeResultUnknown}} {
		t.Run(name, func(t *testing.T) {
			l := newLinkHarness(t)
			id, cmdID := l.lostAnswer(t)
			l.report(t, command.Result{CommandID: cmdID, Success: tc.success})
			l.setSnap(takenAt(deploySnap(1, "1Gi"), l.clock, false)) // 现值正好是方案设的值、只有一个副本可用
			tickAndSettle(l.svc)
			got := l.get(t, id)
			if got.Status != tc.status || lastStep(got).Code != tc.code || len(receiptSteps(got)) != 0 {
				t.Errorf("%s %+v", got.Status, lastStep(got))
			}
			if cmd := l.poll(t); cmd != nil {
				t.Errorf("不改回去：%+v", cmd)
			}
		})
	}
}

// 补不补、算不算与结论相反，按「结论把改动当成做成了没有」定；步骤里已经写着同样结果的不补
func TestLateReceiptCode(t *testing.T) {
	step := func(status, code, cmd string) database.ActionPlanStep {
		return database.ActionPlanStep{Status: status, Code: code, CommandID: cmd}
	}
	issued := step(model.PlanExecuting, "", "f")
	unknown := step(model.PlanWatching, model.PlanCodeResultUnknown, "f")
	rolling := step(model.PlanRollingBack, model.PlanCodeCriteriaNotMet, "r")
	for name, tc := range map[string]struct {
		steps    []database.ActionPlanStep // 最后一步的状态就是方案的状态
		cmd      string
		success  bool
		code     string
		contrary bool
	}{
		"查不清停下，其实执行了":        {[]database.ActionPlanStep{issued, step(model.PlanFailed, model.PlanCodeResumeUnverified, "")}, "f", true, model.PlanCodeLateSuccess, true},
		"查不清停下，确实没执行":        {[]database.ActionPlanStep{issued, step(model.PlanFailed, model.PlanCodeResumeUnverified, "")}, "f", false, model.PlanCodeLateFailure, false},
		"没达标，执行过":            {[]database.ActionPlanStep{issued, unknown, step(model.PlanFailed, model.PlanCodeCriteriaNotMet, "")}, "f", true, model.PlanCodeLateSuccess, false},
		"按现值改回了，其实没执行过":      {[]database.ActionPlanStep{issued, unknown, rolling, step(model.PlanRolledBack, "", "r")}, "f", false, model.PlanCodeLateFailure, true},
		"改回的结果已经写着":          {[]database.ActionPlanStep{issued, unknown, rolling, step(model.PlanRolledBack, "", "r")}, "r", true, "", false},
		"按现值记已改回，改回那条其实失败":   {[]database.ActionPlanStep{issued, unknown, rolling, step(model.PlanRolledBack, "", "")}, "r", false, model.PlanCodeLateRollbackFailure, true},
		"别处改过没改回，改回那条其实成功":   {[]database.ActionPlanStep{issued, unknown, rolling, step(model.PlanFailed, model.PlanCodeChangedElsewhere, "")}, "r", true, model.PlanCodeLateRollbackSuccess, true},
		"等到了成功才观察的":          {[]database.ActionPlanStep{issued, step(model.PlanWatching, "", "f"), step(model.PlanSucceeded, model.PlanCodeCriteriaMet, "")}, "f", true, "", false},
		"当场就记了失败的":           {[]database.ActionPlanStep{issued, step(model.PlanFailed, model.PlanCodeTargetChanged, "f")}, "f", false, "", false},
		"判的时候已经查到回执的":        {[]database.ActionPlanStep{issued, unknown, {Status: model.PlanSucceeded, Code: model.PlanCodeCriteriaMet, ConfirmedBy: model.PlanConfirmedByReceipt}}, "f", true, "", false},
		"已经补过":               {[]database.ActionPlanStep{issued, unknown, step(model.PlanSucceeded, model.PlanCodeCriteriaMet, ""), step(model.PlanSucceeded, model.PlanCodeLateSuccess, "f")}, "f", true, "", false},
		"还没有结论":              {[]database.ActionPlanStep{issued, unknown}, "f", false, "", false},
		"不是这个方案步骤里下发的那条":     {[]database.ActionPlanStep{issued, step(model.PlanFailed, model.PlanCodeResumeUnverified, "")}, "x", true, "", false},
		"抓剖析：成功的回执就是它的结论":    {[]database.ActionPlanStep{issued, step(model.PlanSucceeded, model.PlanCodeProfileCaptured, "f")}, "f", true, "", false},
		"抓剖析：没等到记了失败，后来才报失败": {[]database.ActionPlanStep{issued, step(model.PlanFailed, model.PlanCodeProfileUnreached, "f")}, "f", false, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			code, verify := lateReceiptCode(tc.steps[len(tc.steps)-1].Status, tc.steps, database.PlanReceipt{CommandID: tc.cmd, Success: tc.success})
			if code != tc.code || (verify != "") != tc.contrary {
				t.Errorf("%q %q，期望 %q、相反 %v", code, verify, tc.code, tc.contrary)
			}
		})
	}
}
