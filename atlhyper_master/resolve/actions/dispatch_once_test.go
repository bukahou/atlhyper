package actions

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// interleaveRepo 在批准把方案写成「执行中」（事务已提交）之后插一段动作：
// 跑一轮观察循环，或先取走一份「执行中」的列表留给之后那一轮用（模拟那一轮取完列表、还没处理就被批准赶上）
type interleaveRepo struct {
	database.ActionPlanRepository
	afterCommit func()
	held        []*database.ActionPlan
}

func (r *interleaveRepo) Transition(ctx context.Context, row *database.ActionPlan, from string, step database.ActionPlanStep) (bool, error) {
	ok, err := r.ActionPlanRepository.Transition(ctx, row, from, step)
	r.interleave(ok, err, row, from)
	return ok, err
}

// TransitionGuarded 调查给的方案批准时走这一条（同一条写入里核对来源的报告与事件），插入点相同
func (r *interleaveRepo) TransitionGuarded(ctx context.Context, row *database.ActionPlan, from string, step database.ActionPlanStep, guard database.ActionPlanGuard) (bool, error) {
	ok, err := r.ActionPlanRepository.TransitionGuarded(ctx, row, from, step, guard)
	r.interleave(ok, err, row, from)
	return ok, err
}

func (r *interleaveRepo) interleave(ok bool, err error, row *database.ActionPlan, from string) {
	if ok && err == nil && from == model.PlanProposed && row.Status == model.PlanExecuting && r.afterCommit != nil {
		hook := r.afterCommit
		r.afterCommit = nil // 只插一次
		hook()
	}
}

func (r *interleaveRepo) List(ctx context.Context, q database.ActionPlanQuery) ([]*database.ActionPlan, error) {
	if r.held != nil && slices.Contains(q.Statuses, model.PlanExecuting) {
		rows := r.held
		r.held = nil
		return rows, nil
	}
	return r.ActionPlanRepository.List(ctx, q)
}

func restartChange() *model.PlanChange {
	return &model.PlanChange{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}}
}

// 一次批准只下发一次：观察循环插在「执行中」写进库与登记本进程在处理之间，或拿着取早了的列表，都不能把它当成重启前留下的去接手
func TestPlan_OneApprovalOneDispatch(t *testing.T) {
	for _, tc := range []struct {
		name     string
		capture  bool // 抓剖析
		restart  bool // 重启且入队被明确拒绝
		staleRow bool // 那一轮拿的是批准做完之前取的列表
		auto     bool // 3 档自己批准（不经人）
	}{
		{name: "scale_tick_between_commit_and_issue"},
		{name: "scale_stale_list", staleRow: true},
		{name: "restart_rejected_tick_between", restart: true},
		{name: "capture_tick_between", capture: true},
		{name: "capture_stale_list", capture: true, staleRow: true},
		{name: "auto_scale_tick_between", auto: true},
		{name: "auto_scale_stale_list", auto: true, staleRow: true},
		{name: "auto_restart_rejected_tick_between", auto: true, restart: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, profiles := captureHarness(t)
			h.setSnap(takenAt(deploySnap(2, "512Mi"), h.clock, false))
			repo := &interleaveRepo{ActionPlanRepository: h.svc.repo}
			h.svc.repo = repo
			interleaved := false
			planID := ""
			repo.afterCommit = func() {
				interleaved = true
				if tc.staleRow {
					rows, err := repo.ActionPlanRepository.List(context.Background(), database.ActionPlanQuery{Statuses: []string{model.PlanExecuting}})
					if err != nil || len(rows) != 1 {
						t.Fatalf("取执行中的列表：%d %v", len(rows), err)
					}
					repo.held = rows
					return
				}
				tickAndSettle(h.svc)
				h.svc.wg.Wait()
			}
			change := scaleChange(3)
			if tc.restart {
				change = restartChange()
				h.cmds.createErr = errors.New("入队被拒")
			}
			if tc.auto {
				h.autoReady(PlanPolicy{Propose: true, AutoExecute: true, MaxAutoPerReport: 1, Allowlist: []model.AutonomyRule{
					{Change: change.Kind, TargetKinds: []string{"Deployment"}, Namespaces: []string{"data"}},
				}})
			}
			switch {
			case tc.capture:
				p, err := h.svc.ProposeProfile(context.Background(), "c1", "inc-1", captureChange("db-a"), slowReason())
				if err != nil || p == nil {
					t.Fatalf("建抓剖析的方案：%v", err)
				}
				planID = p.ID
				h.approveAndWait(t, planID)
			case tc.auto:
				planID = h.propose(t, change).ID // 建方案时就自己批准了
				h.svc.wg.Wait()
			default:
				planID = h.propose(t, change).ID
				if _, err := h.svc.Approve(context.Background(), planID, model.PlanActor{Name: "alice"}); err != nil {
					t.Fatal(err)
				}
				h.svc.wg.Wait()
			}
			if tc.staleRow {
				tickAndSettle(h.svc) // 拿着早先那份列表的一轮
				h.svc.wg.Wait()
			}
			got := h.get(t, planID)
			if !interleaved || repo.held != nil {
				t.Fatal("没走到要插的那一段")
			}
			if h.svc.isRunning(planID) {
				t.Error("做完后执行权没放掉")
			}
			switch {
			case tc.capture:
				if len(profiles.captured) != 1 || got.Status != model.PlanSucceeded || len(got.Steps) != 3 {
					t.Errorf("只抓一次、不多记接手那一步：抓了 %d 次 %s %+v", len(profiles.captured), got.Status, got.Steps)
				}
			case tc.restart:
				if h.issued() != 1 || got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeNotIssued {
					t.Errorf("入队被拒的重启记没下发：试了 %d 次 %s %q", h.issued(), got.Status, lastCode(got))
				}
			default:
				ids := map[string]bool{}
				for _, req := range h.cmds.reqs {
					ids[req.CommandID] = true
				}
				if h.issued() != 1 || len(ids) != 1 || got.Status != model.PlanWatching || lastCode(got) != "" {
					t.Errorf("只下发一次：%d 条（%d 个编号）%s %q", h.issued(), len(ids), got.Status, lastCode(got))
				}
			}
			if tc.auto {
				logs := h.audit.logs
				if len(logs) != 1 {
					t.Fatalf("自己执行记一条审计：%+v", logs)
				}
				if tc.restart && (logs[0].Success || logs[0].CommandID != "") {
					t.Errorf("没下发的记失败、不带指令号：%+v", logs[0])
				}
				if !tc.restart && (!logs[0].Success || logs[0].CommandID != h.cmds.reqs[0].CommandID) {
					t.Errorf("下发了的记成功、带那条指令：%+v", logs[0])
				}
			}
		})
	}
}

// approveFaultRepo 批准写「执行中」这一步时按设定出错、报对象正忙或影响 0 行
type approveFaultRepo struct {
	database.ActionPlanRepository
	err    error
	noRows bool
}

func (r *approveFaultRepo) Transition(ctx context.Context, row *database.ActionPlan, from string, step database.ActionPlanStep) (bool, error) {
	if faulted, ok, err := r.fault(row, from); faulted {
		return ok, err
	}
	return r.ActionPlanRepository.Transition(ctx, row, from, step)
}

// TransitionGuarded 调查给的方案批准时走这一条，故障相同
func (r *approveFaultRepo) TransitionGuarded(ctx context.Context, row *database.ActionPlan, from string, step database.ActionPlanStep, guard database.ActionPlanGuard) (bool, error) {
	if faulted, ok, err := r.fault(row, from); faulted {
		return ok, err
	}
	return r.ActionPlanRepository.TransitionGuarded(ctx, row, from, step, guard)
}

// fault 批准那一步要不要模拟故障（faulted），模拟时的结果是 ok、err
func (r *approveFaultRepo) fault(row *database.ActionPlan, from string) (faulted, ok bool, err error) {
	if from == model.PlanProposed && row.Status == model.PlanExecuting {
		if r.err != nil {
			return true, false, r.err
		}
		if r.noRows {
			return true, false, nil
		}
	}
	return false, false, nil
}

// 批准当场结束的每条路径都放掉执行权；放掉之后能再批准，只下发一次
func TestPlan_ApproveReleasesExecutionRight(t *testing.T) {
	for _, tc := range []struct {
		name    string
		repo    *approveFaultRepo
		wantErr error
	}{
		{"写执行中出错", &approveFaultRepo{err: errors.New("库写不进")}, nil},
		{"同一对象被抢先批准", &approveFaultRepo{err: database.ErrActionPlanTargetBusy}, model.ErrPlanTargetBusy},
		{"状态已被改过（0 行）", &approveFaultRepo{noRows: true}, model.ErrPlanState},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			p := h.propose(t, scaleChange(3))
			base := h.svc.repo
			tc.repo.ActionPlanRepository = base
			h.svc.repo = tc.repo
			_, err := h.svc.Approve(context.Background(), p.ID, model.PlanActor{Name: "alice"})
			if err == nil || (tc.wantErr != nil && !errors.Is(err, tc.wantErr)) {
				t.Errorf("返回的错：%v", err)
			}
			if h.issued() != 0 || h.svc.isRunning(p.ID) {
				t.Fatalf("不下发、放掉执行权：下发 %d 次，占着=%v", h.issued(), h.svc.isRunning(p.ID))
			}
			h.svc.repo = base
			if got := h.approveAndWait(t, p.ID); got.Status != model.PlanWatching || h.issued() != 1 || h.svc.isRunning(p.ID) {
				t.Errorf("再批准一次：%s 下发 %d 次", got.Status, h.issued())
			}
		})
	}
	t.Run("入队失败记没下发", func(t *testing.T) {
		h := newHarness(t)
		h.cmds.createErr = errors.New("集群不在线")
		got := h.approveAndWait(t, h.propose(t, scaleChange(3)).ID)
		if got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeNotIssued || h.svc.isRunning(got.ID) {
			t.Errorf("%s %q 占着=%v", got.Status, lastCode(got), h.svc.isRunning(got.ID))
		}
	})
	t.Run("同一方案的另一次批准占着时不动它的执行权", func(t *testing.T) {
		h := newHarness(t)
		p := h.propose(t, scaleChange(3))
		if !h.svc.markRunning(p.ID) {
			t.Fatal("占执行权")
		}
		if _, err := h.svc.Approve(context.Background(), p.ID, model.PlanActor{Name: "bob"}); !errors.Is(err, model.ErrPlanState) {
			t.Errorf("后到的批准：%v", err)
		}
		if h.issued() != 0 || !h.svc.isRunning(p.ID) || h.get(t, p.ID).Status != model.PlanProposed {
			t.Errorf("不下发、不放掉别人的执行权、方案留在待批准")
		}
		h.svc.unmarkRunning(p.ID)
	})
}

// adoptReadFaultRepo 接手时重读方案出错
type adoptReadFaultRepo struct {
	database.ActionPlanRepository
	readErr, writeErr bool
}

func (r *adoptReadFaultRepo) Get(ctx context.Context, id string) (*database.ActionPlan, error) {
	if r.readErr {
		return nil, errors.New("重读方案失败")
	}
	return r.ActionPlanRepository.Get(ctx, id)
}

func (r *adoptReadFaultRepo) Transition(ctx context.Context, row *database.ActionPlan, from string, step database.ActionPlanStep) (bool, error) {
	if r.writeErr {
		return false, errors.New("状态写不进")
	}
	return r.ActionPlanRepository.Transition(ctx, row, from, step)
}

// Conclude 写成结束状态时走这一条，故障相同
func (r *adoptReadFaultRepo) Conclude(ctx context.Context, row *database.ActionPlan, from string, step database.ActionPlanStep, rule database.PlanReceiptRule) (bool, error) {
	if r.writeErr {
		return false, errors.New("状态写不进")
	}
	return r.ActionPlanRepository.Conclude(ctx, row, from, step, rule)
}

// 观察循环接手「执行中」：没拿到有效状态（重读出错、接手那一步写不进）不下发、不抓，放掉执行权；恢复后只做一次
func TestPlan_AdoptNeedsFreshState(t *testing.T) {
	for _, capture := range []bool{false, true} {
		name := "scale_reread_fails"
		if capture {
			name = "capture_resume_step_write_fails"
		}
		t.Run(name, func(t *testing.T) {
			h, profiles := captureHarness(t)
			var id string
			if capture {
				p, err := h.svc.ProposeProfile(context.Background(), "c1", "inc-1", captureChange("db-a"), slowReason())
				if err != nil || p == nil {
					t.Fatalf("建抓剖析的方案：%v", err)
				}
				id = p.ID
			} else {
				id = h.propose(t, scaleChange(3)).ID
			}
			h.orphanExecuting(t, id, command.StatusTimeout)
			h.setSnap(takenAt(hpasCollected(deploySnap(2, "512Mi")), h.clock, false))
			base := h.svc.repo
			h.svc.repo = &adoptReadFaultRepo{ActionPlanRepository: base, readErr: !capture, writeErr: capture}
			tickAndSettle(h.svc)
			h.svc.wg.Wait()
			if h.svc.isRunning(id) || h.issued() != 0 || len(profiles.captured) != 0 {
				t.Errorf("没拿到有效状态时不下发、不抓、放掉执行权：下发 %d 抓 %d", h.issued(), len(profiles.captured))
			}
			h.svc.repo = base
			tickAndSettle(h.svc)
			h.svc.wg.Wait()
			got := h.get(t, id)
			if h.svc.isRunning(id) {
				t.Error("接手做完后执行权没放掉")
			}
			if capture && (len(profiles.captured) != 1 || got.Status != model.PlanSucceeded) {
				t.Errorf("恢复后只抓一次：%d %s", len(profiles.captured), got.Status)
			}
			if !capture && (h.issued() != 1 || got.Status != model.PlanWatching) {
				t.Errorf("恢复后只下发一次：%d %s", h.issued(), got.Status)
			}
		})
	}
}

// 接手的每条当场结束的路径都放掉执行权（之后的轮次还能再接手或判）
func TestPlan_AdoptReleasesExecutionRight(t *testing.T) {
	for _, tc := range []struct {
		name      string
		change    *model.PlanChange
		snap      func(h *harness) *cluster.ClusterSnapshot
		createErr bool
		want      string
	}{
		{"没有快照：下一轮再看", scaleChange(3), func(*harness) *cluster.ClusterSnapshot { return nil }, false, model.PlanExecuting},
		{"快照太旧：下一轮再看", scaleChange(3), func(h *harness) *cluster.ClusterSnapshot {
			return takenAt(deploySnap(2, "512Mi"), h.clock.Add(-10*time.Minute), false)
		}, false, model.PlanExecuting},
		{"已是目标值：进观察", memChange("1Gi"), func(h *harness) *cluster.ClusterSnapshot { return takenAt(deploySnap(2, "1Gi"), h.clock, false) }, false, model.PlanWatching},
		{"对象不在：记失败", scaleChange(3), func(h *harness) *cluster.ClusterSnapshot {
			s := takenAt(deploySnap(2, "512Mi"), h.clock, false)
			s.Deployments = nil
			return s
		}, false, model.PlanFailed},
		{"重新下发没入队：记没下发", scaleChange(3), func(h *harness) *cluster.ClusterSnapshot {
			return takenAt(hpasCollected(deploySnap(2, "512Mi")), h.clock, false)
		}, true, model.PlanFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			p := h.propose(t, tc.change)
			prev := command.StatusTimeout
			if tc.want == model.PlanWatching {
				prev = command.StatusUnknown // 明确没被取走的，现值相符也不进观察
			}
			h.orphanExecuting(t, p.ID, prev)
			h.setSnap(tc.snap(h))
			if tc.createErr {
				h.cmds.createErr = errors.New("入队被拒")
			}
			tickAndSettle(h.svc)
			h.svc.wg.Wait()
			if got := h.get(t, p.ID); got.Status != tc.want {
				t.Errorf("状态：%s", got.Status)
			}
			if h.svc.isRunning(p.ID) {
				t.Error("执行权没放掉")
			}
		})
	}
}
