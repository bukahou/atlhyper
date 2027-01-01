package actions

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

const (
	uidOld = "00000000-0000-0000-0000-000000000001"
	uidNew = "00000000-0000-0000-0000-000000000002"
)

// identified 快照里的 data/db 是哪一个对象：uid 为空 = 旧版 Agent 不带
func identified(s *cluster.ClusterSnapshot, uid string, created time.Time) *cluster.ClusterSnapshot {
	s.Deployments[0].Summary.UID, s.Deployments[0].Summary.CreatedAt = uid, created
	return s
}

// 批准：同名删掉重建（UID 不同）的不执行、方案留在待批准；旧版 Agent 不带 UID 时按创建时间认（弱核对，待批准的缺「改的对象带 UID」）；
// 改版前什么都没记的方案按对象是不是建于方案之后认。对照：同一个对象照常执行
func TestIdentity_ApproveRefusesReplacedTarget(t *testing.T) {
	created := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name            string
		atPropose       func(h *harness) *cluster.ClusterSnapshot
		atApprove       func(h *harness) *cluster.ClusterSnapshot
		forgetIdentity  bool // 模拟改版前建的方案：两列为空
		replaced, noUID bool
	}{
		{"同名重建：UID 不同", func(h *harness) *cluster.ClusterSnapshot { return identified(deploySnap(2, "512Mi"), uidOld, created) },
			func(h *harness) *cluster.ClusterSnapshot {
				return identified(deploySnap(2, "512Mi"), uidNew, h.clock.Add(-time.Minute))
			}, false, true, false},
		{"对照：同一个对象", func(h *harness) *cluster.ClusterSnapshot { return identified(deploySnap(2, "512Mi"), uidOld, created) },
			func(h *harness) *cluster.ClusterSnapshot { return identified(deploySnap(2, "512Mi"), uidOld, created) }, false, false, false},
		{"旧版 Agent：创建时间不同", func(h *harness) *cluster.ClusterSnapshot { return identified(deploySnap(2, "512Mi"), "", created) },
			func(h *harness) *cluster.ClusterSnapshot {
				return identified(deploySnap(2, "512Mi"), "", h.clock.Add(-time.Minute))
			}, false, true, true},
		{"旧版 Agent 对照：创建时间相同", func(h *harness) *cluster.ClusterSnapshot { return identified(deploySnap(2, "512Mi"), "", created) },
			func(h *harness) *cluster.ClusterSnapshot { return identified(deploySnap(2, "512Mi"), "", created) }, false, false, true},
		{"改版前的方案：对象建于方案之后", func(h *harness) *cluster.ClusterSnapshot { return identified(deploySnap(2, "512Mi"), uidOld, created) },
			func(h *harness) *cluster.ClusterSnapshot {
				return identified(deploySnap(2, "512Mi"), uidNew, h.clock.Add(-time.Second))
			}, true, true, false},
		{"改版前的方案对照：对象建于方案之前", func(h *harness) *cluster.ClusterSnapshot { return identified(deploySnap(2, "512Mi"), uidOld, created) },
			func(h *harness) *cluster.ClusterSnapshot { return identified(deploySnap(2, "512Mi"), uidOld, created) }, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.setSnap(tc.atPropose(h))
			p := h.propose(t, memChange("1Gi"))
			if tc.forgetIdentity {
				row, _ := h.svc.repo.Get(context.Background(), p.ID)
				if row.TargetUID == "" {
					t.Fatalf("建方案时应记下 UID：%+v", row)
				}
				if _, err := h.db.Conn.Exec(`UPDATE action_plans SET target_uid = '', target_created_at = '' WHERE id = ?`, p.ID); err != nil {
					t.Fatal(err)
				}
			}
			h.clock = h.clock.Add(time.Minute)
			h.setSnap(takenAt(tc.atApprove(h), h.clock, false))
			pending := h.get(t, p.ID)
			hasGap := false
			for _, g := range pending.Gaps {
				hasGap = hasGap || g.Need == model.PlanNeedTargetUID
			}
			if hasGap != tc.noUID {
				t.Errorf("待批准缺「改的对象带 UID」= %v，要 %v（%+v）", hasGap, tc.noUID, pending.Gaps)
			}
			_, err := h.svc.Approve(context.Background(), p.ID, model.PlanActor{Name: "alice"})
			h.svc.wg.Wait()
			got := h.get(t, p.ID)
			if tc.replaced {
				if !errors.Is(err, model.ErrPlanTargetReplaced) || h.issued() != 0 || got.Status != model.PlanProposed {
					t.Fatalf("不执行、留在待批准：err=%v 发了 %d 条 %s", err, h.issued(), got.Status)
				}
				return
			}
			if err != nil || h.issued() != 1 {
				t.Fatalf("对照：照常执行：err=%v 发了 %d 条", err, h.issued())
			}
		})
	}
}

// 批准之后的四条路（重启后接手、观察、第一次改回去、接着改回去）：对象同名删掉重建了就不下发、不改回、不当成已改回，
// 记 target_replaced 等人看。对照：没重建的照常（接手重发、改回去）
func TestIdentity_AfterApprovalStopsOnReplacedTarget(t *testing.T) {
	created := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for _, phase := range []string{"adopt", "watch", "rollback", "resume"} {
		for _, replaced := range []bool{true, false} {
			name := phase + "/same"
			if replaced {
				name = phase + "/replaced"
			}
			t.Run(name, func(t *testing.T) {
				h := newHarness(t)
				h.setSnap(identified(hpasCollected(deploySnap(2, "512Mi")), uidOld, created))
				p := h.propose(t, memChange("1Gi"))
				uid, at := uidOld, created
				if replaced {
					uid, at = uidNew, h.clock.Add(time.Minute)
				}
				before := 0
				switch phase {
				case "adopt":
					h.orphanExecuting(t, p.ID, command.StatusTimeout) // 上一条没被取走、对象还是原值：没重建时该重发
					h.clock = h.clock.Add(2 * time.Minute)
					h.setSnap(takenAt(identified(hpasCollected(deploySnap(2, "512Mi")), uid, at), h.clock, false))
				default:
					h.approveAndWait(t, p.ID)
					before = 1
					if phase == "resume" {
						h.rollingBackWithIntent(t, p.ID).set(intentCmd, command.StatusTimeout)
					}
					h.clock = h.clock.Add(11 * time.Minute)
					s := deploySnap(1, "1Gi") // 现值是方案设的 1Gi、可用副本没达标：没重建时该改回去
					if phase == "watch" {
						s = deploySnap(2, "1Gi") // 达标：没重建时记达标
					}
					h.setSnap(takenAt(identified(hpasCollected(s), uid, at), h.clock, false))
				}
				tickAndSettle(h.svc)
				h.svc.wg.Wait()
				got := h.get(t, p.ID)
				sent := h.issued() - before
				if replaced {
					if sent != 0 || got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeTargetReplaced {
						t.Fatalf("不下发、停下：新发 %d 条，%s %q", sent, got.Status, lastCode(got))
					}
					return
				}
				wantSent := 1
				if phase == "watch" {
					wantSent = 0
				}
				if sent != wantSent || got.Status == model.PlanFailed {
					t.Fatalf("对照：照常（新发 %d 条，要 %d），%s %q", sent, wantSent, got.Status, lastCode(got))
				}
			})
		}
	}
}

// 建方案时是旧版 Agent（只记了创建时间）、批准时 Agent 已带 UID：批准按创建时间核对过是同一个后重记 UID，
// 之后观察中同名重建（创建时间恰好相同、UID 不同）也认得出
func TestIdentity_ApprovalRecordsUIDForLaterChecks(t *testing.T) {
	created := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	h := newHarness(t)
	h.setSnap(identified(deploySnap(2, "512Mi"), "", created))
	p := h.propose(t, memChange("1Gi"))
	h.setSnap(identified(deploySnap(2, "512Mi"), uidOld, created))
	h.approveAndWait(t, p.ID)
	if row, _ := h.svc.repo.Get(context.Background(), p.ID); row.TargetUID != uidOld || !row.TargetCreatedAt.Equal(created) {
		t.Fatalf("批准时重记：%q %v", row.TargetUID, row.TargetCreatedAt)
	}
	h.clock = h.clock.Add(11 * time.Minute)
	h.setSnap(takenAt(identified(deploySnap(2, "1Gi"), uidNew, created), h.clock, false))
	tickAndSettle(h.svc)
	if got := h.get(t, p.ID); got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeTargetReplaced {
		t.Fatalf("同一秒重建、UID 不同：%s %q", got.Status, lastCode(got))
	}
}

// 容量页对同一对象再建方案：旧方案的对象已删掉重建（批准会被拒、留在待批准挡着）时，把旧的当场作废（target_replaced）、另建一份，
// 新的按现在的对象记身份。对照：同一个对象照旧返回那一份；旧版 Agent 不带 UID 时按创建时间认
func TestIdentity_ProposeChangeReplacesStalePlan(t *testing.T) {
	created := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name     string
		before   func(h *harness) *cluster.ClusterSnapshot
		after    func(h *harness) *cluster.ClusterSnapshot
		replaced bool
	}{
		{"同名重建：UID 不同", func(*harness) *cluster.ClusterSnapshot { return identified(deploySnap(2, "512Mi"), uidOld, created) },
			func(h *harness) *cluster.ClusterSnapshot {
				return identified(deploySnap(2, "512Mi"), uidNew, h.clock.Add(-time.Minute))
			}, true},
		{"对照：同一个对象", func(*harness) *cluster.ClusterSnapshot { return identified(deploySnap(2, "512Mi"), uidOld, created) },
			func(*harness) *cluster.ClusterSnapshot { return identified(deploySnap(2, "512Mi"), uidOld, created) }, false},
		{"旧版 Agent：创建时间不同", func(*harness) *cluster.ClusterSnapshot { return identified(deploySnap(2, "512Mi"), "", created) },
			func(h *harness) *cluster.ClusterSnapshot {
				return identified(deploySnap(2, "512Mi"), "", h.clock.Add(-time.Minute))
			}, true},
		{"对照：对象这一轮不在快照里（判不了）", func(*harness) *cluster.ClusterSnapshot { return identified(deploySnap(2, "512Mi"), uidOld, created) },
			func(*harness) *cluster.ClusterSnapshot { return &cluster.ClusterSnapshot{} }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			ctx := context.Background()
			h.setSnap(tc.before(h))
			old, err := h.svc.ProposeChange(ctx, "c1", model.PlanSourceCapacity, *memChange("768Mi"), "alice")
			if err != nil {
				t.Fatal(err)
			}
			h.clock = h.clock.Add(time.Hour)
			h.setSnap(tc.after(h))
			again, err := h.svc.ProposeChange(ctx, "c1", model.PlanSourceCapacity, *memChange("640Mi"), "bob")
			if err != nil {
				t.Fatal(err)
			}
			stale := h.get(t, old.ID)
			if !tc.replaced {
				if again.ID != old.ID || stale.Status != model.PlanProposed {
					t.Fatalf("同一个对象照旧返回那一份：%s vs %s，旧的 %s", again.ID, old.ID, stale.Status)
				}
				return
			}
			if again.ID == old.ID || again.Status != model.PlanProposed || again.Steps[0].Actor != "bob" {
				t.Fatalf("旧方案的对象已重建：要另建一份：%+v", again)
			}
			if stale.Status != model.PlanExpired || lastCode(stale) != model.PlanCodeTargetReplaced {
				t.Errorf("旧的当场作废：%s %q", stale.Status, lastCode(stale))
			}
			if _, err := h.svc.Approve(ctx, again.ID, model.PlanActor{Name: "bob"}); err != nil {
				t.Errorf("新的按现在的对象记身份，能批准：%v", err)
			}
		})
	}
}
