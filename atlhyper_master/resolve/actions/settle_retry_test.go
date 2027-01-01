package actions

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// settleFaultRepo 已经拿到执行结果、把结果写成从 from 出去的那一步时，前 failures 次写库出错
type settleFaultRepo struct {
	database.ActionPlanRepository
	from     string
	failures int
	failed   int
}

func (r *settleFaultRepo) Transition(ctx context.Context, row *database.ActionPlan, from string, step database.ActionPlanStep) (bool, error) {
	if from == r.from && row.Status != from && r.failed < r.failures {
		r.failed++
		return false, errors.New("结果写不进")
	}
	return r.ActionPlanRepository.Transition(ctx, row, from, step)
}

// Conclude 写成结束状态时走这一条，故障相同
func (r *settleFaultRepo) Conclude(ctx context.Context, row *database.ActionPlan, from string, step database.ActionPlanStep, rule database.PlanReceiptRule) (bool, error) {
	if from == r.from && row.Status != from && r.failed < r.failures {
		r.failed++
		return false, errors.New("结果写不进")
	}
	return r.ActionPlanRepository.Conclude(ctx, row, from, step, rule)
}

// 已经知道的执行结果写库出错：留着原指令号、步骤与时刻只补写，不重新执行；库恢复后在预期的前一个状态仍成立时写入
func TestPlan_KnownResultOnlyRewritten(t *testing.T) {
	for _, name := range []string{"scale_accepted", "restart_not_issued", "rollback_done"} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			from, want, sent := model.PlanExecuting, model.PlanWatching, 1
			var p *model.ActionPlan
			switch name {
			case "rollback_done":
				p = h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
				from, want, sent = model.PlanRollingBack, model.PlanRolledBack, 2
				h.clock = h.clock.Add(11 * time.Minute)
				h.setSnap(takenAt(deploySnap(1, "1Gi"), h.clock, false)) // 没达标；改回的指令一直没反映到快照上
			case "restart_not_issued":
				p = h.propose(t, restartChange())
				h.cmds.createErr = errors.New("入队被拒")
				want = model.PlanFailed
				h.setSnap(takenAt(deploySnap(2, "512Mi"), h.clock, false))
			default:
				p = h.propose(t, scaleChange(3))
				h.setSnap(takenAt(deploySnap(2, "512Mi"), h.clock, false)) // 指令执行了、快照还没反映
			}
			repo := &settleFaultRepo{ActionPlanRepository: h.svc.repo, from: from, failures: 2}
			h.svc.repo = repo
			if name == "rollback_done" {
				tickAndSettle(h.svc)
			} else {
				_, err := h.svc.Approve(context.Background(), p.ID, model.PlanActor{Name: "alice"})
				if name == "restart_not_issued" && !errors.Is(err, model.ErrPlanResultPending) {
					t.Errorf("没下发、记失败也没写成时批准不能报成功：%v", err)
				}
				if name != "restart_not_issued" && err != nil {
					t.Fatal(err)
				}
			}
			h.svc.wg.Wait()
			if repo.failed != 1 || h.issued() != sent || h.get(t, p.ID).Status != from {
				t.Fatalf("没走到第一次写结果出错：出错 %d 次、下发 %d 次、%s", repo.failed, h.issued(), h.get(t, p.ID).Status)
			}
			resultAt := h.clock
			for round := 1; round <= 2; round++ {
				h.clock = h.clock.Add(30 * time.Second)
				tickAndSettle(h.svc)
				h.svc.wg.Wait()
				got := h.get(t, p.ID)
				if h.issued() != sent || repo.failed != 2 {
					t.Errorf("第 %d 轮：只补写结果、不重发（下发 %d 次、写出错 %d 次）", round, h.issued(), repo.failed)
				}
				if round == 1 && got.Status != from {
					t.Errorf("第 1 轮补写仍出错：状态不往前走：%s", got.Status)
				}
				if round == 2 {
					if got.Status != want || h.svc.isRunning(p.ID) {
						t.Errorf("补写成了：%s，占着=%v", got.Status, h.svc.isRunning(p.ID))
					}
					if name == "restart_not_issued" && lastCode(got) != model.PlanCodeNotIssued {
						t.Errorf("入队被拒仍记没下发：%q", lastCode(got))
					}
					written := 0
					for _, st := range got.Steps {
						if st.Status == want && st.CommandID != "" && st.At == resultAt.UTC().Format(time.RFC3339) {
							written++
						}
					}
					if written != 1 {
						t.Errorf("补写的那一步带原指令号与拿到结果的时刻：%+v", got.Steps)
					}
				}
			}
		})
	}
}

// 补写之前方案已被别处写成别的状态：以库里的为准，丢掉这个结果（也不再占着方案）
func TestPlan_KnownResultDroppedWhenStateMoved(t *testing.T) {
	h := newHarness(t)
	p := h.propose(t, scaleChange(3))
	h.setSnap(takenAt(deploySnap(2, "512Mi"), h.clock, false))
	base := h.svc.repo
	h.svc.repo = &settleFaultRepo{ActionPlanRepository: base, from: model.PlanExecuting, failures: 1}
	if _, err := h.svc.Approve(context.Background(), p.ID, model.PlanActor{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	h.svc.wg.Wait()
	h.planInState(t, p.ID, model.PlanExecuting, model.PlanFailed) // 别处写成了失败
	h.svc.repo = base
	tickAndSettle(h.svc)
	got := h.get(t, p.ID)
	if got.Status != model.PlanFailed || h.issued() != 1 || h.svc.isRunning(p.ID) {
		t.Errorf("以库里的为准：%s 下发 %d 次 占着=%v", got.Status, h.issued(), h.svc.isRunning(p.ID))
	}
}
