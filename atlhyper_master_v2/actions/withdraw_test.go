package actions

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/agentsdk"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
)

func lastStep(p *model.ActionPlan) model.PlanStep { return p.Steps[len(p.Steps)-1] }

// 批准之后 Agent 还没来取：点撤回撤得掉——指令不再交出去、历史记已撤回，方案结束为已撤回，写明谁撤的，时间线有一条
func TestWithdraw_BeforeAgentTakesIt(t *testing.T) {
	l := newLinkHarness(t)
	p := l.approve(t, l.propose(t, memChange("1Gi")).ID)
	if !p.Withdrawable {
		t.Fatal("还没被取走：应给出能撤回")
	}
	got, err := l.svc.Withdraw(context.Background(), p.ID, "bob")
	if err != nil {
		t.Fatal(err)
	}
	l.svc.wg.Wait() // 等结果的那一方被唤醒，不用等到超时
	got = l.get(t, got.ID)
	if st := lastStep(got); got.Status != model.PlanWithdrawn || st.Actor != "bob" || st.Code != model.PlanCodeWithdrawn || got.Withdrawable {
		t.Errorf("撤回之后：%s %+v", got.Status, st)
	}
	cmdID := executingCommand(got)
	if row := l.history(t, cmdID); row.Status != command.StatusRevoked || row.FinishedAt == nil || row.ErrorMessage == "" {
		t.Errorf("指令历史：%+v", row)
	}
	if st, _ := l.bus.GetCommandStatus(cmdID); st == nil || st.Status != command.StatusRevoked {
		t.Errorf("内存里的状态：%+v", st)
	}
	if cmd := l.poll(t); cmd != nil {
		t.Errorf("撤回了还交出去：%+v", cmd)
	}
	if kinds := l.timelineKinds(t); !slices.Contains(kinds, "plan_withdrawn/bob/withdrawn") {
		t.Errorf("时间线：%v", kinds)
	}
	if _, err := l.svc.Withdraw(context.Background(), p.ID, "bob"); !errors.Is(err, model.ErrPlanState) {
		t.Errorf("再撤一次：%v", err)
	}
	// 同一对象放开了：能再批准一个
	if _, err := l.svc.Approve(context.Background(), l.propose(t, memChange("2Gi")).ID, model.PlanActor{Name: "alice"}); err != nil {
		t.Errorf("撤回之后同一对象应能再批准：%v", err)
	}
}

// Agent 已经取走：如实说撤不掉，方案照常执行与观察
func TestWithdraw_AfterTakenIsRefused(t *testing.T) {
	l := newLinkHarness(t)
	p := l.approve(t, l.propose(t, memChange("1Gi")).ID)
	cmd := l.poll(t)
	if cmd == nil {
		t.Fatal("Agent 应取到指令")
	}
	if l.history(t, cmd.ID).Status != command.StatusRunning || l.get(t, p.ID).Withdrawable {
		t.Fatal("取走之后历史记执行中，不再给撤回")
	}
	if _, err := l.svc.Withdraw(context.Background(), p.ID, "bob"); !errors.Is(err, model.ErrPlanCommandTaken) {
		t.Fatalf("撤不掉要明说：%v", err)
	}
	if code := l.report(t, command.Result{CommandID: cmd.ID, Success: true}); code != 200 {
		t.Fatalf("回报：%d", code)
	}
	l.svc.wg.Wait()
	if got := l.get(t, p.ID); got.Status != model.PlanWatching {
		t.Errorf("照常进观察：%s", got.Status)
	}
}

// 撤回恰好插在「队列里取出来了」与「记成已取走」之间：撤回赢，取出来的不交出去
func TestWithdraw_WinsBetweenPopAndClaim(t *testing.T) {
	l := newLinkHarness(t)
	p := l.approve(t, l.propose(t, memChange("1Gi")).ID)
	var withdrawErr error
	l.server = agentsdk.NewServer(agentsdk.Config{Bus: l.bus, CmdRepo: l.db.Command, AuthMode: agentsdk.AuthModeOff, CommandTimeout: 20 * time.Millisecond,
		Gate: gateFunc(func(ctx context.Context, cmdID string) (bool, error) {
			allowed, err := l.svc.AllowDelivery(ctx, cmdID) // 核对时还该下发
			_, withdrawErr = l.svc.Withdraw(ctx, p.ID, "bob")
			return allowed, err
		})})
	if cmd := l.poll(t); cmd != nil {
		t.Errorf("已撤回的指令交出去了：%+v", cmd)
	}
	if withdrawErr != nil || l.get(t, p.ID).Status != model.PlanWithdrawn {
		t.Errorf("撤回应成：%v %s", withdrawErr, l.get(t, p.ID).Status)
	}
}

type gateFunc func(context.Context, string) (bool, error)

func (f gateFunc) AllowDelivery(ctx context.Context, cmdID string) (bool, error) {
	return f(ctx, cmdID)
}

// 同时来取与撤回：只有一方成——交出去了撤回就说撤不掉，撤回成了就没交出去
func TestWithdraw_RacesTakenExactlyOneWins(t *testing.T) {
	l := newLinkHarness(t)
	taken, withdrawn := 0, 0
	for i := 0; i < 40; i++ {
		p := l.approve(t, l.propose(t, memChange("1Gi")).ID)
		var wg sync.WaitGroup
		var cmd *command.Command
		var err error
		start := make(chan struct{})
		wg.Add(2)
		go func() { defer wg.Done(); <-start; cmd = l.poll(t) }()
		go func() { defer wg.Done(); <-start; _, err = l.svc.Withdraw(context.Background(), p.ID, "bob") }()
		close(start)
		wg.Wait()
		status := l.history(t, executingCommand(l.get(t, p.ID))).Status
		switch {
		case cmd != nil && errors.Is(err, model.ErrPlanCommandTaken) && status == command.StatusRunning:
			taken++
			l.report(t, command.Result{CommandID: cmd.ID, Success: false, Error: "x"}) // 放开这个对象
			l.svc.wg.Wait()
		case cmd == nil && err == nil && status == command.StatusRevoked:
			withdrawn++
		default:
			t.Fatalf("第 %d 次：交出去 %v，撤回 %v，历史 %s", i, cmd != nil, err, status)
		}
	}
	if taken+withdrawn != 40 {
		t.Errorf("取走 %d 撤回 %d", taken, withdrawn)
	}
}

// Agent 还没来取，下发的理由已经不在：来取的那一刻（或观察循环先看到时）撤掉、写明为什么。理由还在的照常交出去
func TestWithdraw_WhenReasonIsGone(t *testing.T) {
	for name, tc := range map[string]struct {
		auto     bool // AtlHyper 自己批准的
		approved string
		move     func(l *linkHarness)
		want     string // 撤回的原因；空 = 照常交出去
	}{
		"事件进了恢复观察":        {move: func(l *linkHarness) { l.moveIncident(t, string(aiops.StateRecovery)) }, want: model.PlanCodeIncidentRecovered},
		"事件关闭":            {move: func(l *linkHarness) { l.closeIncident(t) }, want: model.PlanCodeIncidentRecovered},
		"批准时就已恢复，人看过才批准的": {approved: string(aiops.StateRecovery), move: func(*linkHarness) {}},
		"批准时就已恢复，之后关闭":    {approved: string(aiops.StateRecovery), move: func(l *linkHarness) { l.closeIncident(t) }, want: model.PlanCodeIncidentRecovered},
		"自动执行被关掉":         {auto: true, move: func(l *linkHarness) { l.policy.p.AutoExecute = false }, want: model.PlanCodeAutoDisabled},
		"白名单不再包括它":        {auto: true, move: func(l *linkHarness) { l.policy.p.Allowlist = nil }, want: model.PlanCodeAutoDisabled},
		"人批准的不看自动执行开关":    {move: func(l *linkHarness) { l.policy.p.AutoExecute = false }},
		"自动执行，理由都在":       {auto: true, move: func(*linkHarness) {}},
	} {
		for _, by := range []string{"来取时", "观察循环"} {
			t.Run(name+"/"+by, func(t *testing.T) {
				l := newLinkHarness(t)
				var id string
				if tc.auto {
					l.autoReady(scaleAllowlist())
					id = l.propose(t, scaleChange(3)).ID
				} else {
					id = l.propose(t, memChange("1Gi")).ID
					if tc.approved != "" {
						l.moveIncident(t, tc.approved)
					}
					l.approve(t, id)
				}
				if st := l.get(t, id).Status; st != model.PlanExecuting {
					t.Fatalf("前置条件：执行中，实际 %s", st)
				}
				tc.move(l)
				if by == "观察循环" {
					l.svc.tick()
				}
				cmd := l.poll(t)
				got := l.get(t, id)
				if tc.want == "" {
					if cmd == nil || got.Status != model.PlanExecuting {
						t.Errorf("理由还在：应照常交出去：%v %s", cmd, got.Status)
					}
					return
				}
				l.svc.wg.Wait()
				if st := lastStep(got); cmd != nil || got.Status != model.PlanWithdrawn || st.Code != tc.want || st.Actor != actorSystem {
					t.Errorf("应撤掉并写明 %s：交出去 %v，%s %+v", tc.want, cmd != nil, got.Status, st)
				}
				if row := l.history(t, executingCommand(got)); row.Status != command.StatusRevoked {
					t.Errorf("指令历史：%s", row.Status)
				}
			})
		}
	}
}

func (l *linkHarness) closeIncident(t *testing.T) {
	t.Helper()
	if err := l.db.AIOpsIncident.Resolve(context.Background(), "inc-1", l.clock, aiops.CloseReasonRecovered); err != nil {
		t.Fatal(err)
	}
}

// 取走之后事件才恢复：照做，并写明「批准后事件已恢复，指令当时已经取走」；事件没恢复的不写
func TestTakenBeforeRecovery_NotedAndContinues(t *testing.T) {
	for name, recovered := range map[string]bool{"执行完之前恢复了": true, "没恢复": false} {
		t.Run(name, func(t *testing.T) {
			l := newLinkHarness(t)
			p := l.approve(t, l.propose(t, memChange("1Gi")).ID)
			cmd := l.poll(t)
			if recovered {
				l.moveIncident(t, string(aiops.StateRecovery))
			}
			l.svc.tick() // 已被取走的不撤
			l.report(t, command.Result{CommandID: cmd.ID, Success: true})
			l.svc.wg.Wait()
			got := l.get(t, p.ID)
			noted := slices.ContainsFunc(got.Steps, func(st model.PlanStep) bool { return st.Code == model.PlanCodeRecoveredAfterTaken })
			if got.Status != model.PlanWatching || noted != recovered {
				t.Errorf("%s，写明 %v：%+v", got.Status, noted, got.Steps)
			}
			if inTimeline := slices.Contains(l.timelineKinds(t), "plan_recovered_after_taken//recovered_after_taken"); inTimeline != recovered {
				t.Errorf("时间线：%v", l.timelineKinds(t))
			}
			// 这一步只是标记：不算又执行了一次，观察照旧从执行完成起
			if st := watchEntryStep(got); st == nil || st.CommandID != cmd.ID || st.Code != "" {
				t.Errorf("进观察的那一步：%+v", st)
			}
		})
	}
}

// claimFails 记「已取走」时前 n 次写不进
type claimFails struct {
	database.CommandHistoryRepository
	n int
}

func (r *claimFails) Claim(ctx context.Context, cmdID string, at time.Time) (database.CommandClaim, error) {
	if r.n > 0 {
		r.n--
		return database.CommandClaimLost, errors.New("database is locked")
	}
	return r.CommandHistoryRepository.Claim(ctx, cmdID, at)
}

// 记不下「已取走」的写指令不交出去、留在队列里，库好了下一次照常交
func TestClaim_WriteFailureKeepsCommandQueued(t *testing.T) {
	l := newLinkHarness(t)
	p := l.approve(t, l.propose(t, memChange("1Gi")).ID)
	l.server = agentsdk.NewServer(agentsdk.Config{Bus: l.bus, CmdRepo: &claimFails{CommandHistoryRepository: l.db.Command, n: 1}, Gate: l.svc,
		AuthMode: agentsdk.AuthModeOff, CommandTimeout: 20 * time.Millisecond})
	if rec := l.serve("GET", "/agent/commands?cluster_id=c1&topic=ops", nil); rec.Code != 500 {
		t.Fatalf("记不下时不交：%d %s", rec.Code, rec.Body)
	}
	if got := l.get(t, p.ID); !got.Withdrawable {
		t.Error("没交出去：仍能撤回")
	}
	if cmd := l.poll(t); cmd == nil {
		t.Error("库好了应照常交出去")
	}
}

// 来取指令的连接已经断了：取出来的放回队列，下一次来取照常拿到，历史不记成已取走
func TestClaim_DisconnectedPollKeepsCommandQueued(t *testing.T) {
	l := newLinkHarness(t)
	p := l.approve(t, l.propose(t, memChange("1Gi")).ID)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if cmd, err := l.pollCtx(ctx); cmd != nil || err == nil {
		t.Fatalf("连接断了：%v %v", cmd, err)
	}
	if !l.get(t, p.ID).Withdrawable {
		t.Error("没交出去：仍是等待中")
	}
	if cmd := l.poll(t); cmd == nil {
		t.Error("下一次来取应拿到")
	}
}

// 主控重启时指令还没被取走：确定没执行。批准之后事件恢复了的撤掉，没恢复的照旧重新下发
func TestAdopt_NeverTakenRechecksReasonBeforeResend(t *testing.T) {
	for name, recovered := range map[string]bool{"事件已恢复": true, "事件还在": false} {
		t.Run(name, func(t *testing.T) {
			l := newLinkHarness(t)
			l.setSnap(takenAt(deploySnap(2, "512Mi"), l.clock, false))
			p := l.approve(t, l.propose(t, memChange("1Gi")).ID)
			// 主控重启：内存里的队列与执行权都没了
			restarted, _ := l.restartedService(t, l.db.Command)
			restarted.SetIncidentTimeline(l.db.AIOpsIncident)
			restarted.incidents = l.db.AIOpsIncident
			l.svc = restarted
			l.connect(t)
			if recovered {
				l.moveIncident(t, string(aiops.StateRecovery))
			}
			if n, err := l.ops.MarkLostResults(context.Background(), time.Now().Add(2*time.Minute)); err != nil || n != 1 {
				t.Fatalf("没被取走的指令要有结论：%d %v", n, err)
			}
			if row := l.history(t, executingCommand(l.get(t, p.ID))); row.Status != command.StatusTimeout {
				t.Fatalf("没被取走 = 确定没执行：%s", row.Status)
			}
			l.svc.tick()
			cmd, got := l.poll(t), l.get(t, p.ID)
			if recovered && (cmd != nil || got.Status != model.PlanWithdrawn || lastStep(got).Code != model.PlanCodeIncidentRecovered) {
				t.Errorf("事件已恢复：不再下发，记已撤回：%v %s %+v", cmd, got.Status, lastStep(got))
			}
			resent := slices.ContainsFunc(got.Steps, func(st model.PlanStep) bool { return st.Code == model.PlanCodeResumed })
			if resent == recovered {
				t.Errorf("重新下发 %v（事件已恢复时一条都不该再入队）：%+v", resent, got.Steps)
			}
			if !recovered && (cmd == nil || got.Status != model.PlanExecuting) {
				t.Errorf("事件还在：照旧重新下发：%v %s", cmd, got.Status)
			}
		})
	}
}
