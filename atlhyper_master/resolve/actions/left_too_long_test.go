package actions

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// 主控停了很久才起来、或还原了一份方案没做完时做的备份：库里还写着观察中 / 改回去中 / 执行中，而期限早就过了。
// 这段时间没人看着，不知道后来发生过什么：一律不自动改回、不重新下发，标待核实等人看

const daysLater = 24 * time.Hour

// comeBack 过了 after 之后主控才起来：同一个库、新的进程，手上是 snap 那样的新快照
func (h *harness) comeBack(t *testing.T, after time.Duration, snap *cluster.ClusterSnapshot, records CommandRecords) *fakeCmds {
	t.Helper()
	h.clock = h.clock.Add(after)
	next, cmds := h.restartedService(t, records)
	for range 4 { // 多跑几轮：第一轮停住了，后面几轮也不能再动
		h.setSnap(takenAt(snap, h.clock, false))
		tickAndSettle(next)
		h.clock = h.clock.Add(watchTick)
	}
	return cmds
}

func (h *harness) wantLeft(t *testing.T, id string, cmds *fakeCmds) {
	t.Helper()
	got := h.get(t, id)
	if got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeLeftTooLong || got.NeedsVerification != model.PlanVerifyLeftTooLong {
		t.Errorf("应当停下、标待核实：%s %q %q", got.Status, lastCode(got), got.NeedsVerification)
	}
	if len(cmds.reqs) != 0 {
		t.Errorf("不该自动写集群，发了 %d 条，第一条 %+v", len(cmds.reqs), cmds.reqs[0])
	}
}

// 观察期满很久才第一次判、这时没达标：不改回
func TestLeftTooLong_WatchingNotMet(t *testing.T) {
	for _, seen := range []bool{true, false} {
		h := newHarness(t)
		p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
		if seen { // 停之前看到过滚动完成
			h.clock = h.clock.Add(time.Minute)
			h.setSnap(takenAt(deploySnap(2, "1Gi"), h.clock, false))
			tickAndSettle(h.svc)
		}
		h.wantLeft(t, p.ID, h.comeBack(t, daysLater, deploySnap(1, "1Gi"), nil))
	}
}

// 从滚动完成起盯的，停之前没看到滚动完成：不从现在起另开一段观察（盯满后又会自动改回）
func TestLeftTooLong_DoesNotStartAnotherWatch(t *testing.T) {
	h, _, p := serviceHarness(t, &apm.APMService{Name: "db-api", Namespace: "data", P99Ms: 900, SpanCount: 500})
	h.wantLeft(t, p.ID, h.comeBack(t, daysLater, tracedSnapWith(2, "1Gi", "", time.Time{}), nil))
}

// 对照：主控一直在跑、或只停了一会儿，照旧按观察期判，没达标自动改回；期满顺延的那一段也一样
func TestLeftTooLong_WithinWatchUnchanged(t *testing.T) {
	for name, after := range map[string]time.Duration{"刚期满": defaultWatch + watchTick, "顺延完": defaultWatch + noDataGrace, "停了一会儿": defaultWatch + noDataGrace + leftSlack - time.Minute} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
			cmds := h.comeBack(t, after, deploySnap(1, "1Gi"), nil)
			if got := h.get(t, p.ID); got.Status != model.PlanRolledBack || len(cmds.reqs) != 1 {
				t.Errorf("应当照旧改回：%s %q，发了 %d 条", got.Status, lastCode(got), len(cmds.reqs))
			}
		})
	}
}

// 停之前看到过滚动完成、起来时条件都满足：结论清楚，照旧记达标（不写集群）
func TestLeftTooLong_MetStillCounts(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.clock = h.clock.Add(time.Minute)
	h.setSnap(takenAt(deploySnap(2, "1Gi"), h.clock, false))
	tickAndSettle(h.svc)
	cmds := h.comeBack(t, daysLater, deploySnap(2, "1Gi"), nil)
	if got := h.get(t, p.ID); got.Status != model.PlanSucceeded || got.NeedsVerification != "" || len(cmds.reqs) != 0 {
		t.Errorf("%s %q %q", got.Status, lastCode(got), got.NeedsVerification)
	}
}

// 停在「改回去中」、改回的指令没发过或没被取走：过了很久不再补发
func TestLeftTooLong_RollbackNotReissued(t *testing.T) {
	for name, prev := range map[string]string{"没发过": "", "没被取走": command.StatusTimeout} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
			records := h.rollingBackWithIntent(t, p.ID)
			if prev != "" {
				records.set(intentCmd, prev)
			}
			h.wantLeft(t, p.ID, h.comeBack(t, daysLater, deploySnap(1, "1Gi"), records))
		})
	}
}

// 停在「执行中」：没被取走的不再重发（没改过东西，不用核实）；对象已是方案设的值、重启的，不从现在起另开一段观察
func TestLeftTooLong_ExecutingNotTakenOver(t *testing.T) {
	withHPAs := func(s *cluster.ClusterSnapshot) *cluster.ClusterSnapshot {
		s.HPAs = []cluster.HorizontalPodAutoscaler{}
		return s
	}
	restart := &model.PlanChange{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}}
	for _, tc := range []struct {
		name         string
		change       *model.PlanChange
		prev         string
		snap         *cluster.ClusterSnapshot
		code, verify string
	}{
		{"没被取走、还是原值", scaleChange(3), command.StatusTimeout, withHPAs(deploySnap(2, "512Mi")), model.PlanCodeNotDelivered, ""},
		{"执行成功过、已是目标值", scaleChange(3), command.StatusSuccess, scaledToThree(), model.PlanCodeLeftTooLong, model.PlanVerifyLeftTooLong},
		{"结果不明、已是目标值", scaleChange(3), command.StatusUnknown, scaledToThree(), model.PlanCodeLeftTooLong, model.PlanVerifyResultUnknown},
		{"执行成功过、现在不是目标值", scaleChange(3), command.StatusSuccess, deploySnap(2, "512Mi"), model.PlanCodeChangedElsewhere, ""},
		{"重启", restart, command.StatusSuccess, deploySnap(2, "512Mi"), model.PlanCodeLeftTooLong, model.PlanVerifyLeftTooLong},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			p := h.propose(t, tc.change)
			records := h.orphanExecuting(t, p.ID, tc.prev)
			cmds := h.comeBack(t, daysLater, tc.snap, records)
			got := h.get(t, p.ID)
			if got.Status != model.PlanFailed || lastCode(got) != tc.code || got.NeedsVerification != tc.verify || len(cmds.reqs) != 0 {
				t.Errorf("%s %q 待核实 %q 发了 %d 条，want failed %q %q 0", got.Status, lastCode(got), got.NeedsVerification, len(cmds.reqs), tc.code, tc.verify)
			}
		})
	}
}

// 停在「执行中」的抓剖析：过了很久不再去抓（当时的现场早就没了）
func TestLeftTooLong_CaptureNotRetaken(t *testing.T) {
	h, profiles := captureHarness(t)
	ctx := context.Background()
	p, _ := h.svc.ProposeProfile(ctx, "c1", "inc-1", captureChange("db-a"), slowReason())
	row, _, err := h.svc.load(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	row.Status = model.PlanExecuting
	if _, err := h.svc.repo.Transition(ctx, row, model.PlanProposed, database.ActionPlanStep{At: h.clock, Status: model.PlanExecuting, Actor: "alice", CommandID: "cmd-old"}); err != nil {
		t.Fatal(err)
	}
	h.clock = h.clock.Add(daysLater)
	tickAndSettle(h.svc)
	got := h.get(t, p.ID)
	if got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeLeftTooLong || got.NeedsVerification != "" || len(profiles.captured) != 0 {
		t.Errorf("%s %q %q 抓了 %d 次", got.Status, lastCode(got), got.NeedsVerification, len(profiles.captured))
	}
}

// 改回去之后的那一段没人看着：不说恢复了没有
func TestLeftTooLong_AfterRollbackUnjudged(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.clock = h.clock.Add(11 * time.Minute)
	h.setSnap(takenAt(deploySnap(1, "1Gi"), h.clock, false))
	tickAndSettle(h.svc)
	if got := h.get(t, p.ID); got.Status != model.PlanRolledBack {
		t.Fatalf("先改回：%s", got.Status)
	}
	h.comeBack(t, daysLater, deploySnap(1, "512Mi"), nil)
	if got := h.get(t, p.ID); got.AfterRollback != model.PlanAfterRollbackUnjudged || lastCode(got) != model.PlanCodeLeftTooLong {
		t.Errorf("%q %q", got.AfterRollback, lastCode(got))
	}
}
