package actions

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// rollbackIntentRepo 第一次把观察中写成「改回去中」时：出错（fail），或在这之前另一方已把方案写成了失败（影响 0 行）
type rollbackIntentRepo struct {
	database.ActionPlanRepository
	fail      bool
	attempted bool
}

func (r *rollbackIntentRepo) Transition(ctx context.Context, row *database.ActionPlan, from string, step database.ActionPlanStep) (bool, error) {
	if from == model.PlanWatching && row.Status == model.PlanRollingBack && !r.attempted {
		r.attempted = true
		if r.fail {
			return false, errors.New("改回去中写不进")
		}
		other := *row
		other.Status = model.PlanFailed
		if ok, err := r.ActionPlanRepository.Transition(ctx, &other, from, database.ActionPlanStep{At: step.At, Status: model.PlanFailed, Actor: "bob"}); err != nil || !ok {
			return false, errors.New("模拟另一方写失败没写成")
		}
	}
	return r.ActionPlanRepository.Transition(ctx, row, from, step)
}

// 没达标要改回去：「改回去中」写成了才下发改回的指令。写不进的这一轮不发、下一轮重判时再写再发；
// 已被别处改成别的状态（影响 0 行）就停，不发
func TestPlan_RollbackOnlyAfterIntentWritten(t *testing.T) {
	for _, tc := range []struct {
		name       string
		repo       *rollbackIntentRepo // nil = 不插故障（阳性对照）
		wantFirst  int                 // 第一轮发了几条改回的指令
		wantTotal  int                 // 两轮共几条
		wantStatus string
	}{
		{"normal", nil, 1, 1, model.PlanRolledBack},
		{"write_failed_then_retried", &rollbackIntentRepo{fail: true}, 0, 1, model.PlanRolledBack},
		{"changed_by_another_writer", &rollbackIntentRepo{}, 0, 0, model.PlanFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
			approved := h.issued()
			h.clock = h.clock.Add(11 * time.Minute)
			h.setSnap(takenAt(deploySnap(1, "1Gi"), h.clock, false)) // 只有一个副本可用：没达标
			if tc.repo != nil {
				tc.repo.ActionPlanRepository = h.svc.repo
				h.svc.repo = tc.repo
			}
			tickAndSettle(h.svc)
			first := h.issued() - approved
			h.clock = h.clock.Add(30 * time.Second)
			h.setSnap(takenAt(deploySnap(1, "1Gi"), h.clock, false)) // 改回的指令没反映到快照上
			tickAndSettle(h.svc)
			got := h.get(t, p.ID)
			if tc.repo != nil && !tc.repo.attempted {
				t.Fatal("没走到写改回去中那一步")
			}
			if first != tc.wantFirst || h.issued()-approved != tc.wantTotal || got.Status != tc.wantStatus {
				t.Errorf("第一轮 %d 条、两轮共 %d 条 %s（要 %d、%d、%s）", first, h.issued()-approved, got.Status, tc.wantFirst, tc.wantTotal, tc.wantStatus)
			}
		})
	}
}
