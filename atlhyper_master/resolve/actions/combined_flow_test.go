package actions

import (
	"context"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/apm"
	"AtlHyper/model/command"
)

// 几条规矩碰在一起时的整条路（单条各有自己的测试）。

// restart 主控重启：内存里的队列与执行权都没了，库、档位、报告照旧
func (l *linkHarness) restart(t *testing.T, routing IncidentRouting) {
	t.Helper()
	svc, _ := l.restartedService(t, l.db.Command)
	svc.SetIncidentTimeline(l.db.AIOpsIncident)
	svc.SetIncidentRouting(routing)
	svc.SetAutoGuard(AutoGuard{Records: l.records, Graph: l.records})
	svc.incidents = l.db.AIOpsIncident
	l.svc = svc
	l.connect(t)
}

// 撤回了、主控随即重启：不会重新下发。之后 Agent 却回报这条执行成功（与「没有执行」相反）→ 待核实，同一对象不自己动手；
// 人核实之后放开，新的方案照常自己执行
func TestFlow_WithdrawnRestartedThenContraryReceipt(t *testing.T) {
	ctx := context.Background()
	l := newLinkHarness(t)
	l.setSnap(withUIDs(takenAt(deploySnap(2, "512Mi"), l.clock, false)))
	p := l.approve(t, l.propose(t, memChange("1Gi")).ID)
	cmdID := executingCommand(p)
	if _, err := l.svc.Withdraw(ctx, p.ID, "bob"); err != nil {
		t.Fatal(err)
	}
	l.svc.wg.Wait()

	reports := &fakeReports{byIncident: map[string][]int64{"inc-1": {7}}, findings: map[int64]string{7: goodFindings}}
	l.restart(t, IncidentRouting{Reports: reports})
	if _, err := l.ops.MarkLostResults(ctx, time.Now().Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	tickAndSettle(l.svc)
	if cmd, got := l.poll(t), l.get(t, p.ID); cmd != nil || got.Status != model.PlanWithdrawn || got.NeedsVerification != "" {
		t.Fatalf("撤回了的重启后不再下发：%v %s %q", cmd, got.Status, got.NeedsVerification)
	}

	if code := l.report(t, command.Result{CommandID: cmdID, Success: true}); code != 200 {
		t.Fatalf("回报：%d", code)
	}
	if got := l.get(t, p.ID); got.Status != model.PlanWithdrawn || got.NeedsVerification == "" {
		t.Fatalf("与「没有执行」相反的回执：结论不改，标待核实：%s %q", got.Status, got.NeedsVerification)
	}

	l.autoReady(scaleAllowlist())
	l.svc.SetIncidentRouting(IncidentRouting{Reports: reports})
	propose := func() *model.ActionPlan {
		t.Helper()
		if err := l.svc.ProposeFromReport(ctx, "c1", "inc-1", 7, []model.InvestigationProposal{{Title: "a", Change: scaleChange(3)}}); err != nil {
			t.Fatal(err)
		}
		list, err := plansIn(l.svc, ctx, "c1", "inc-1")
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(list, func(x *model.ActionPlan) bool { return x.Change.Kind == model.ChangeScale })
		return list[i]
	}
	held := propose()
	if held.Status != model.PlanProposed || l.poll(t) != nil {
		t.Fatalf("没核实之前不自己动手：%s", held.Status)
	}
	if _, err := l.svc.Verify(ctx, p.ID, "alice", model.PlanVerifyRequest{Outcome: model.PlanVerifiedNoEffect, Note: "还是 512Mi"}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.svc.Keep(ctx, held.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	l.clock = l.clock.Add(time.Second)
	l.autoReady(scaleAllowlist())
	l.svc.SetIncidentRouting(IncidentRouting{Reports: reports})
	if got := propose(); got.Status != model.PlanExecuting || l.poll(t) == nil {
		t.Errorf("核实之后放开：%s", got.Status)
	}
}

// 自己执行的方案还没被取走时主控重启，这期间同一对象上一次的结果变成待核实：接手时不再重新下发，写明为什么
func TestFlow_ResendHeldWhenPreviousBecameUnverified(t *testing.T) {
	ctx := context.Background()
	l := newLinkHarness(t)
	reports := l.autoReady(scaleAllowlist())
	p := l.propose(t, scaleChange(3))
	if p.Status != model.PlanExecuting || p.ApprovedBy != actorSystem {
		t.Fatalf("前提：自己执行了、还没被取走：%s %s", p.Status, p.ApprovedBy)
	}
	l.restart(t, IncidentRouting{Reports: reports})
	if _, err := l.db.Conn.Exec(`INSERT INTO action_plans (id, cluster_id, source, title, change_json, watch_seconds, reversible, status, target_key, created_at, updated_at, needs_verification,
			rationale, before_json, approved_by, criteria_note, reason_json, approval_gaps, after_rollback, evidence_json)
		VALUES ('plan-old', 'c1', 'manual', 't', '{"kind":"scale"}', 600, 1, 'succeeded', ?, '2026-12-01T00:00:00Z', '2026-12-01T00:01:00Z', 'receipt_contradicts', '', '', '', '', '', '', '', '')`, p.Change.EntityKey()); err != nil {
		t.Fatal(err)
	}
	if n, err := l.ops.MarkLostResults(ctx, time.Now().Add(2*time.Minute)); err != nil || n != 1 {
		t.Fatalf("没被取走的指令要有结论：%d %v", n, err)
	}
	tickAndSettle(l.svc)
	if cmd, got := l.poll(t), l.get(t, p.ID); cmd != nil || got.Status != model.PlanWithdrawn || lastCode(got) != model.PlanCodePreviousUnverified {
		t.Errorf("不再下发、写明上一次待核实：%v %s %q", cmd, got.Status, lastCode(got))
	}
}

// 方案在观察时原来的事件关了，维护时段里同一对象又断了一下（计划内的一起）：计划内的不拦，没达标照常改回去；
// 改回后还在盯的时候那一起到点转成正常故障：接着盯完、写下结果，不再动对象
func TestFlow_MaintenanceWindowWhileWatchingAndAfterRollback(t *testing.T) {
	h, svc, p := serviceHarness(t, &apm.APMService{Name: "db-api", Namespace: "data", P99Ms: 450, SpanCount: 500})
	planned := reopened(h, dbKey, func(i *database.AIOpsIncident) { i.ExpectedKind = aiops.ExpectedKindWindow })
	h.svc.SetIncidentRouting(IncidentRouting{Entities: planned})
	h.setSnap(tracedSnapWith(2, "1Gi", "", time.Time{}))
	start := h.clock.Add(time.Minute)
	h.tickAt(start)
	h.tickAt(start.Add(10 * time.Minute))
	if got := h.get(t, p.ID); got.Status != model.PlanRolledBack || got.AfterRollback != model.PlanAfterRollbackWatching {
		t.Fatalf("计划内的一起不拦改回：%s %q %q", got.Status, lastCode(got), got.AfterRollback)
	}
	issued := len(h.cmds.reqs)

	overdue := h.clock
	planned.rows[0].ExpectedOverdueAt = &overdue
	if planned.rows[0].IsExpected() {
		t.Fatal("前提：到点转成正常故障后不算计划内")
	}
	h.setSnap(tracedSnapWith(2, "512Mi", "", time.Time{}))
	svc.stats = &apm.APMService{Name: "db-api", Namespace: "data", P99Ms: 900, SpanCount: 500}
	h.tickAt(h.clock.Add(time.Minute))
	h.tickAt(h.clock.Add(10 * time.Minute))
	got := h.get(t, p.ID)
	if got.Status != model.PlanRolledBack || got.AfterRollback != model.PlanAfterRollbackNotRecovered || len(h.cmds.reqs) != issued {
		t.Errorf("接着盯完、写下结果、不再下发：%s %q 多下发 %d", got.Status, got.AfterRollback, len(h.cmds.reqs)-issued)
	}
}
