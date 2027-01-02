package actions

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/command"
)

// lostAnswerPlan 批准一个改动，Agent 取走了、结果没传回来：观察中
func (h *harness) lostAnswerPlan(t *testing.T, c *model.PlanChange) *model.ActionPlan {
	t.Helper()
	h.cmds.err = mq.ErrWaitTimeout
	p := h.approveAndWait(t, h.propose(t, c).ID)
	h.cmds.err = nil
	if p.Status != model.PlanWatching || lastCode(p) != model.PlanCodeResultUnknown {
		t.Fatalf("前置条件：观察中、结果没回来：%s %q", p.Status, lastCode(p))
	}
	return p
}

// unverifiedPlan 结果没传回来、期满没达标：没有改回去，待核实
func (h *harness) unverifiedPlan(t *testing.T) *model.ActionPlan {
	t.Helper()
	p := h.lostAnswerPlan(t, memChange("1Gi"))
	h.rollBackNow(t, p.ID)
	if p = h.get(t, p.ID); p.Status != model.PlanFailed || p.NeedsVerification != model.PlanVerifyResultUnknown {
		t.Fatalf("前置条件：待核实：%s %q", p.Status, p.NeedsVerification)
	}
	return p
}

// 执行结果没传回来：没达标也不改回去，标待核实；达标仍按现值记，不用核实；后来收到成功的回执照常改回去
func TestVerify_UnknownResultIsNotRolledBack(t *testing.T) {
	for _, tc := range []struct {
		name          string
		receipt       string // 期满之前指令历史里后来记下的
		available     int32
		status, code  string
		verify        string
		rollbackSends int
	}{
		{"没达标、一直没有回执", "", 1, model.PlanFailed, model.PlanCodeResultUnverified, model.PlanVerifyResultUnknown, 0},
		{"没达标、历史里也是结果未知", command.StatusUnknown, 1, model.PlanFailed, model.PlanCodeResultUnverified, model.PlanVerifyResultUnknown, 0},
		{"没达标、后来收到成功的回执", command.StatusSuccess, 1, model.PlanRolledBack, "", "", 1},
		{"达标、一直没有回执", "", 2, model.PlanSucceeded, model.PlanCodeCriteriaMet, "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			records := &fakeRecords{}
			h.svc.SetCommandRecords(records)
			p := h.lostAnswerPlan(t, memChange("1Gi"))
			if tc.receipt != "" {
				records.set(executingCommand(p), tc.receipt)
			}
			sent := h.issued()
			h.clock = h.clock.Add(11 * time.Minute)
			h.setSnap(takenAt(deploySnap(tc.available, "1Gi"), h.clock, false))
			tickAndSettle(h.svc)
			got := h.get(t, p.ID)
			if got.Status != tc.status || lastCode(got) != tc.code || got.NeedsVerification != tc.verify {
				t.Errorf("%s / %q / 待核实 %q，期望 %s / %q / %q", got.Status, lastCode(got), got.NeedsVerification, tc.status, tc.code, tc.verify)
			}
			if n := h.issued() - sent; n != tc.rollbackSends {
				t.Errorf("改回去的指令发了 %d 条，期望 %d", n, tc.rollbackSends)
			}
			if tc.verify != "" && (!got.Verifiable || got.VerifyAbout != model.PlanVerifyAboutChange || got.VerifyNoteMax != model.PlanVerifyNoteMax) {
				t.Errorf("能核实、核实的是改动：%+v", got)
			}
		})
	}
}

// 同一条指令先后回报了相反的结果：没达标也不改回去，等人核实
func TestVerify_ConflictingReceiptsAreNotRolledBack(t *testing.T) {
	l := newLinkHarness(t)
	p := l.approve(t, l.propose(t, memChange("1Gi")).ID)
	cmd := l.poll(t)
	l.report(t, command.Result{CommandID: cmd.ID, Success: true})
	l.svc.wg.Wait()
	l.report(t, command.Result{CommandID: cmd.ID, Success: false, Error: "raw", Code: command.CodeForbidden})
	if got := l.get(t, p.ID); got.Status != model.PlanWatching || got.NeedsVerification != model.PlanVerifyConflicting || got.Verifiable {
		t.Fatalf("前置条件：还在观察、待核实，结束了才能核实：%+v", got)
	}
	if _, err := l.svc.Verify(context.Background(), p.ID, "bob", model.PlanVerifyRequest{Outcome: model.PlanVerifiedEffective, Note: "看过了"}); !errors.Is(err, model.ErrPlanNotToVerify) {
		t.Errorf("还没结束不收：%v", err)
	}
	l.rollBackNow(t, p.ID)
	got := l.get(t, p.ID)
	if got.Status != model.PlanFailed || got.ConclusionStep().Code != model.PlanCodeResultUnverified || got.NeedsVerification != model.PlanVerifyConflicting || !got.Verifiable {
		t.Errorf("没有改回去、待核实：%s %+v", got.Status, lastStep(got))
	}
	if again := l.poll(t); again != nil {
		t.Errorf("不该下发改回去的指令：%+v", again)
	}
}

// 服务指标达标、但重启有没有执行没法确认：同样待核实
func TestVerify_UnconfirmedRestartNeedsVerification(t *testing.T) {
	h := newHarness(t)
	p := h.lostAnswerPlan(t, restartChange())
	h.clock = h.clock.Add(11 * time.Minute)
	h.setSnap(takenAt(deploySnap(2, "512Mi"), h.clock, false))
	tickAndSettle(h.svc)
	if got := h.get(t, p.ID); lastCode(got) != model.PlanCodeRestartUnconfirmed || got.NeedsVerification != model.PlanVerifyResultUnknown {
		t.Errorf("%s %q 待核实 %q", got.Status, lastCode(got), got.NeedsVerification)
	}
}

// 查指令历史出错的那一轮不下结论：不能因为一次读库失败就当成没有回执
func TestVerify_HistoryReadErrorWaits(t *testing.T) {
	h := newHarness(t)
	records := &fakeRecords{}
	h.svc.SetCommandRecords(records)
	p := h.lostAnswerPlan(t, memChange("1Gi"))
	records.set(executingCommand(p), command.StatusSuccess)
	records.err = errors.New("db busy")
	h.rollBackNow(t, p.ID)
	if got := h.get(t, p.ID); got.Status != model.PlanWatching {
		t.Fatalf("读不到历史的这一轮先不判：%s %q", got.Status, lastCode(got))
	}
	records.err = nil
	tickAndSettle(h.svc)
	if got := h.get(t, p.ID); got.Status != model.PlanRolledBack {
		t.Errorf("读到成功的回执：照常改回去：%s %q", got.Status, lastCode(got))
	}
}

// 改回去的指令等到上限没有结果：不说「改回去也失败了」，留在改回去中接着核对；宽限期过了仍不明、现值也不是原值 → 待核实
func TestVerify_RollbackWithoutAnswer(t *testing.T) {
	h := newHarness(t)
	records := &fakeRecords{}
	h.svc.SetCommandRecords(records)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.cmds.err = mq.ErrWaitTimeout
	h.rollBackNow(t, p.ID)
	got := h.get(t, p.ID)
	if got.Status != model.PlanRollingBack {
		t.Fatalf("结果没回来：留在改回去中：%s %q", got.Status, lastCode(got))
	}
	records.set(lastStep(got).CommandID, command.StatusUnknown)
	sent := h.issued()
	h.clock = h.clock.Add(noDataGrace + time.Minute)
	h.setSnap(takenAt(deploySnap(1, "1Gi"), h.clock, false))
	tickAndSettle(h.svc)
	got = h.get(t, p.ID)
	if got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeResumeUnverified || got.NeedsVerification != model.PlanVerifyRollbackUnknown || got.VerifyAbout != model.PlanVerifyAboutRollback {
		t.Errorf("待核实的是改回去的那条：%s %q %q %q", got.Status, lastCode(got), got.NeedsVerification, got.VerifyAbout)
	}
	if h.issued() != sent {
		t.Errorf("不该重发：%d → %d", sent, h.issued())
	}
}

// 主控重启后接手：上一条执行的指令结果不明而停下的，都待核实；明确没执行的不用
func TestVerify_AdoptedPlans(t *testing.T) {
	for _, tc := range []struct{ name, prev, memory, code, verify string }{
		{"结果未知、过了宽限期还是原值", command.StatusUnknown, "512Mi", model.PlanCodeResumeUnverified, model.PlanVerifyResultUnknown},
		{"结果未知、值被改成了别的", command.StatusUnknown, "768Mi", model.PlanCodeChangedElsewhere, model.PlanVerifyResultUnknown},
		{"没被取走、值被改成了别的", command.StatusTimeout, "768Mi", model.PlanCodeChangedElsewhere, ""},
		{"明确失败", command.StatusFailed, "512Mi", model.PlanCodeCommandFailed, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			p := h.propose(t, memChange("1Gi"))
			records := h.orphanExecuting(t, p.ID, tc.prev)
			h.clock = h.clock.Add(noDataGrace + time.Minute)
			h.setSnap(takenAt(deploySnap(2, tc.memory), h.clock, false))
			next, _ := h.restartedService(t, records)
			tickAndSettle(next)
			next.wg.Wait()
			if got := h.get(t, p.ID); got.Status != model.PlanFailed || lastCode(got) != tc.code || got.NeedsVerification != tc.verify {
				t.Errorf("%s %q 待核实 %q，期望 %q %q", got.Status, lastCode(got), got.NeedsVerification, tc.code, tc.verify)
			}
		})
	}
}

// 同一个对象上一次的结果还没核实：不自动动手，方案留在待批准并写明；人批准不拦，批准时缺的这一项记下；核实之后放开
func TestVerify_BlocksAutoUntilVerified(t *testing.T) {
	h := newHarness(t)
	h.realIncident(t, "inc-1", string(aiops.StateIncident))
	previous := h.unverifiedPlan(t)
	timeline := h.withTimeline()
	h.setSnap(deploySnap(2, "1Gi"))
	h.autoReady(scaleAllowlist())

	held := h.propose(t, scaleChange(3))
	h.svc.wg.Wait()
	if held = h.get(t, held.ID); held.Status != model.PlanProposed || gapNeeds(held.Gaps) != model.PlanNeedPreviousVerified {
		t.Fatalf("没有自动执行，缺的是上一次还没核实：%s %s", held.Status, gapNeeds(held.Gaps))
	}
	if len(held.PreviousUnverified) != 1 || held.PreviousUnverified[0].PlanID != previous.ID || held.PreviousUnverified[0].Reason != model.PlanVerifyResultUnknown || held.PreviousUnverified[0].IncidentID != "inc-1" {
		t.Errorf("写明是哪一次：%+v", held.PreviousUnverified)
	}
	if !slices.Contains(timelineTypes(timeline), aiops.TimelinePlanAutoHeld) {
		t.Errorf("时间线写明没有自动执行：%v", timelineTypes(timeline))
	}

	approved := h.approveAndWait(t, held.ID)
	if approved.Status != model.PlanWatching || gapNeeds(approved.ApprovalGaps) != model.PlanNeedPreviousVerified {
		t.Errorf("人批准不拦，记下缺的这一项：%s %s", approved.Status, gapNeeds(approved.ApprovalGaps))
	}
	h.planInState(t, approved.ID, model.PlanWatching, model.PlanKept) // 腾出对象

	if _, err := h.svc.Verify(context.Background(), previous.ID, "bob", model.PlanVerifyRequest{Outcome: model.PlanVerifiedNoEffect, Note: "看过了，内存上限还是 512Mi"}); err != nil {
		t.Fatal(err)
	}
	h.autoReady(scaleAllowlist())
	auto := h.propose(t, scaleChange(3))
	h.svc.wg.Wait()
	if auto = h.get(t, auto.ID); auto.ApprovedBy != model.PlanActorSystem {
		t.Errorf("核实之后放开：%s %s", auto.Status, gapNeeds(auto.Gaps))
	}
}

// 核对通过到写入批准之间，同一对象上一次的方案刚变成待核实：自动执行不写、不下发
func TestVerify_BlocksAutoAtTheLastMoment(t *testing.T) {
	h := newHarness(t)
	previous := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.clock = h.clock.Add(11 * time.Minute)
	h.setSnap(takenAt(deploySnap(2, "1Gi"), h.clock, false))
	tickAndSettle(h.svc)
	h.autoReady(scaleAllowlist())
	sent := h.issued()
	h.atLastMoment(func() {
		if _, err := h.db.Conn.Exec(`UPDATE action_plans SET needs_verification = ? WHERE id = ?`, model.PlanVerifyContradicted, previous.ID); err != nil {
			t.Error(err)
		}
	})
	p := h.propose(t, scaleChange(3))
	h.svc.wg.Wait()
	if p = h.get(t, p.ID); p.Status != model.PlanProposed || h.issued() != sent {
		t.Errorf("没有自动执行：%s，下发 %d → %d", p.Status, sent, h.issued())
	}
}

// 自动执行的方案，指令还没被 Agent 取走时上一次变成了待核实：撤掉
func TestVerify_WithdrawsAutoBeforeTaken(t *testing.T) {
	h := newHarness(t)
	h.autoReady(scaleAllowlist())
	h.cmds.block = true
	p := h.propose(t, scaleChange(3))
	if p.Status != model.PlanExecuting {
		t.Fatalf("前置条件：自动执行了：%s", p.Status)
	}
	if code, err := h.svc.mootCode(context.Background(), p); code != "" || err != nil {
		t.Fatalf("前置条件：理由还在：%q %v", code, err)
	}
	if _, err := h.db.Conn.Exec(`INSERT INTO action_plans (id, cluster_id, source, title, change_json, watch_seconds, reversible, status, target_key, created_at, updated_at, needs_verification,
			rationale, before_json, approved_by, criteria_note, reason_json, approval_gaps, after_rollback, evidence_json)
		VALUES ('plan-old', 'c1', 'manual', 't', '{"kind":"scale"}', 600, 1, 'succeeded', ?, '2026-12-01T00:00:00Z', '2026-12-01T00:01:00Z', 'receipt_contradicts', '', '', '', '', '', '', '', '')`, p.Change.EntityKey()); err != nil {
		t.Fatal(err)
	}
	if code, err := h.svc.mootCode(context.Background(), p); code != model.PlanCodePreviousUnverified || err != nil {
		t.Errorf("上一次待核实：撤掉：%q %v", code, err)
	}
	p.ApprovedBy = "alice"
	if code, _ := h.svc.mootCode(context.Background(), p); code != "" {
		t.Errorf("人批准的不撤：%q", code)
	}
}

// 核实：记谁、什么时候、生效了没有与那句话，结论不改；进时间线；清掉待核实，再核实一次不收
func TestVerify_Records(t *testing.T) {
	h := newHarness(t)
	h.realIncident(t, "inc-1", string(aiops.StateIncident))
	h.svc.SetIncidentTimeline(h.db.AIOpsIncident)
	p := h.unverifiedPlan(t)
	ctx := context.Background()
	for name, req := range map[string]model.PlanVerifyRequest{
		"没选":     {Note: "看过了"},
		"没写":     {Outcome: model.PlanVerifiedEffective, Note: "  "},
		"写太长":    {Outcome: model.PlanVerifiedEffective, Note: strings.Repeat("字", model.PlanVerifyNoteMax+1)},
		"认不出的结论": {Outcome: "maybe", Note: "看过了"},
	} {
		if _, err := h.svc.Verify(ctx, p.ID, "bob", req); !errors.Is(err, model.ErrPlanVerifyInvalid) {
			t.Errorf("%s：应拒绝：%v", name, err)
		}
	}
	before := p.UpdatedAt
	h.clock = h.clock.Add(time.Hour)
	got, err := h.svc.Verify(ctx, p.ID, "bob", model.PlanVerifyRequest{Outcome: model.PlanVerifiedEffective, Note: " 上限已是 1Gi "})
	if err != nil {
		t.Fatal(err)
	}
	st := lastStep(got)
	if st.Status != model.PlanFailed || st.Code != model.PlanCodeVerifiedEffective || st.Actor != "bob" || st.Note != "上限已是 1Gi" || st.At != h.clock.Format(time.RFC3339) {
		t.Errorf("核实那一步：%+v", st)
	}
	if got.Status != model.PlanFailed || got.ConclusionStep().Code != model.PlanCodeResultUnverified || got.NeedsVerification != "" || got.Verifiable || got.UpdatedAt != before {
		t.Errorf("结论不改、待核实清掉：%+v", got)
	}
	rows, err := h.db.AIOpsIncident.GetTimeline(ctx, "inc-1")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(rows); n == 0 || rows[n-1].EventType != aiops.TimelinePlanVerified || !strings.Contains(rows[n-1].Detail, "上限已是 1Gi") || !strings.Contains(rows[n-1].Detail, "bob") {
		t.Errorf("时间线：%+v", rows)
	}
	if _, err := h.svc.Verify(ctx, p.ID, "carol", model.PlanVerifyRequest{Outcome: model.PlanVerifiedNoEffect, Note: "x"}); !errors.Is(err, model.ErrPlanNotToVerify) {
		t.Errorf("已经核实过：%v", err)
	}
	if hidden := got.Redacted(false, true, true); lastStep(hidden).Note != "" || lastStep(hidden).Actor != "" || lastStep(got).Note == "" {
		t.Errorf("看不到操作人的看不到那句话，原对象不变：%+v", lastStep(hidden))
	}
}

// 没有待核实、还没结束的不收
func TestVerify_OnlyWhenPending(t *testing.T) {
	h := newHarness(t)
	watching := h.lostAnswerPlan(t, memChange("1Gi"))
	req := model.PlanVerifyRequest{Outcome: model.PlanVerifiedEffective, Note: "看过了"}
	if _, err := h.svc.Verify(context.Background(), watching.ID, "bob", req); !errors.Is(err, model.ErrPlanNotToVerify) {
		t.Errorf("还在观察：%v", err)
	}
	if _, err := h.svc.Verify(context.Background(), "plan-none", "bob", req); !errors.Is(err, model.ErrPlanNotFound) {
		t.Errorf("没有这份方案：%v", err)
	}
}

// 过了保留期也不删待核实的方案与它的事件：删了就等于没人核实过却放开了；核实之后照常删
func TestVerify_RetentionKeepsUnverified(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.realIncident(t, "inc-1", string(aiops.StateIncident))
	attached := h.unverifiedPlan(t)
	detached, err := h.svc.ProposeChange(ctx, "c1", model.PlanSourceManual, memChangeOf("other", "1Gi"), "alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Conn.Exec(`UPDATE action_plans SET status = 'failed', needs_verification = 'result_unknown', updated_at = '2026-01-01T00:00:00Z' WHERE id = ?`, detached.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Conn.Exec(`UPDATE aiops_incidents SET resolved_at = '2026-01-01T00:00:00Z' WHERE id = 'inc-1'`); err != nil {
		t.Fatal(err)
	}
	purge := func() {
		t.Helper()
		if _, err := h.svc.PurgeDetachedBefore(ctx, h.clock); err != nil {
			t.Fatal(err)
		}
		if _, err := h.db.AIOpsIncident.DeleteResolvedBefore(ctx, h.clock); err != nil {
			t.Fatal(err)
		}
	}
	purge()
	for _, id := range []string{attached.ID, detached.ID} {
		if row, err := h.db.ActionPlans.Get(ctx, id); row == nil || err != nil {
			t.Errorf("待核实的不删 %s：%v %v", id, row, err)
		}
	}
	if inc, err := h.db.AIOpsIncident.GetByID(ctx, "inc-1"); inc == nil || err != nil {
		t.Errorf("挂着待核实方案的事件不删：%v %v", inc, err)
	}
	for _, id := range []string{attached.ID, detached.ID} {
		if _, err := h.svc.Verify(ctx, id, "bob", model.PlanVerifyRequest{Outcome: model.PlanVerifiedNoEffect, Note: "看过了"}); err != nil {
			t.Fatal(err)
		}
	}
	purge()
	for _, id := range []string{attached.ID, detached.ID} {
		if row, _ := h.db.ActionPlans.Get(ctx, id); row != nil {
			t.Errorf("核实之后照常删：%s", id)
		}
	}
}

var _ database.ActionPlanRepository = (*lastMomentRepo)(nil)
