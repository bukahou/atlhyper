package actions

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/model_v3/command"
)

// 上一个发布版的表结构（第 84 版起是后来的）
const releasedSchema = 83

// upgrade 主控在这一刻升级：库从上一个发布版迁上来，队列与执行权都没了。asOld 把库里的内容改成那一版会写的样子
func (l *linkHarness) upgrade(t *testing.T, asOld func(conn *sql.DB)) {
	t.Helper()
	l.svc.Stop()
	l.db = sqlitetest.UpgradeFrom(t, l.db, releasedSchema, asOld)
	repo.Init(l.db, sqlite.NewDialect())
	svc := NewPlanService(l.db.ActionPlans, nil, l.snaps, l.db.AIOpsIncident, l.policy, l.audit)
	svc.now = func() time.Time { return l.clock }
	svc.SetCommandRecords(l.db.Command)
	svc.SetIncidentTimeline(l.db.AIOpsIncident)
	t.Cleanup(svc.Stop)
	l.svc = svc
	l.connect(t)
}

// issuedByOld 旧版把指令交出去时，历史仍写着等待中
func issuedByOld(t *testing.T) func(conn *sql.DB) {
	return func(conn *sql.DB) {
		if _, err := conn.Exec(`UPDATE command_history SET status = 'pending', started_at = NULL WHERE status IN ('pending', 'running')`); err != nil {
			t.Fatal(err)
		}
	}
}

func (l *linkHarness) settleLost(t *testing.T) {
	t.Helper()
	if _, err := l.ops.MarkLostResults(context.Background(), time.Now().Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
}

// 指令在路上时升级：旧版的历史分不清交没交出去 ⇒ 一条都不重新下发。升级之后回执到了就照常接着观察；
// 一直没有回执、对象还是原值的，过了宽限期停下、待核实
func TestUpgrade_CommandOnItsWay(t *testing.T) {
	for name, answered := range map[string]bool{"升级后回执到了": true, "一直没有回执": false} {
		t.Run(name, func(t *testing.T) {
			l := newLinkHarness(t)
			l.setSnap(takenAt(deploySnap(2, "512Mi"), l.clock, false))
			p := l.approve(t, l.propose(t, memChange("1Gi")).ID)
			taken := l.poll(t)
			if taken == nil {
				t.Fatal("前提：Agent 取走了")
			}
			l.upgrade(t, issuedByOld(t))
			if answered {
				if code := l.report(t, command.Result{CommandID: taken.ID, Success: true}); code != 200 {
					t.Fatalf("升级后回报：%d", code)
				}
			}
			l.settleLost(t)
			tickAndSettle(l.svc)
			l.svc.wg.Wait()
			got := l.get(t, p.ID)
			if cmd := l.poll(t); cmd != nil {
				t.Fatalf("不能重新下发：%+v", cmd)
			}
			if answered {
				if got.Status != model.PlanWatching || got.NeedsVerification != "" {
					t.Errorf("照常观察：%s %q", got.Status, got.NeedsVerification)
				}
				return
			}
			if got.Status != model.PlanExecuting {
				t.Fatalf("宽限期内先等：%s", got.Status)
			}
			l.clock = l.clock.Add(noDataGrace + time.Minute)
			l.setSnap(takenAt(deploySnap(2, "512Mi"), l.clock, false))
			tickAndSettle(l.svc)
			got = l.get(t, p.ID)
			if cmd := l.poll(t); cmd != nil || got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeResumeUnverified || got.NeedsVerification != model.PlanVerifyResultUnknown {
				t.Errorf("停下、待核实、不重发：%v %s %q %q", cmd, got.Status, lastCode(got), got.NeedsVerification)
			}
		})
	}
}

// 方案在观察中升级：接着看完。有执行回执的，没达标照常改回去、再盯一段；旧版记着「结果没传回来」的，没达标不改回、待核实；达标的照记达标
func TestUpgrade_PlanBeingWatched(t *testing.T) {
	for name, c := range map[string]struct {
		answered  bool
		available int32
		status    string
		verify    string
		rollback  bool
	}{
		"有回执、没达标":  {true, 1, model.PlanRolledBack, "", true},
		"有回执、达标":   {true, 2, model.PlanSucceeded, "", false},
		"没有回执、没达标": {false, 1, model.PlanFailed, model.PlanVerifyResultUnknown, false},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLinkHarness(t)
			l.setSnap(takenAt(deploySnap(2, "512Mi"), l.clock, false))
			p := l.approve(t, l.propose(t, memChange("1Gi")).ID)
			cmd := l.poll(t)
			if code := l.report(t, command.Result{CommandID: cmd.ID, Success: true}); code != 200 {
				t.Fatalf("回报：%d", code)
			}
			l.svc.wg.Wait()
			if got := l.get(t, p.ID); got.Status != model.PlanWatching {
				t.Fatalf("前提：观察中：%s", got.Status)
			}
			l.upgrade(t, func(conn *sql.DB) {
				if c.answered {
					return
				}
				if _, err := conn.Exec(`UPDATE command_history SET status = 'unknown', result = ''`); err != nil {
					t.Fatal(err)
				}
				if _, err := conn.Exec(`UPDATE action_plan_steps SET code = 'result_unknown' WHERE status = 'watching'`); err != nil {
					t.Fatal(err)
				}
			})
			l.settleLost(t)

			at := l.clock.Add(11 * time.Minute)
			l.clock = at
			l.setSnap(takenAt(deploySnap(c.available, "1Gi"), at, false))
			judged := make(chan struct{})
			go func() { tickAndSettle(l.svc); close(judged) }() // 改回去时要等到结果
			sentBack := false
			for done := false; !done; {
				select {
				case <-judged:
					done = true
				default:
				}
				if cmd := l.poll(t); cmd != nil {
					sentBack = true
					if code := l.report(t, command.Result{CommandID: cmd.ID, Success: true}); code != 200 {
						t.Fatalf("回报改回：%d", code)
					}
				}
			}
			l.svc.wg.Wait()
			if sentBack != c.rollback {
				t.Errorf("改不改回：%v，期望 %v", sentBack, c.rollback)
			}
			got := l.get(t, p.ID)
			if got.Status != c.status || got.NeedsVerification != c.verify {
				t.Errorf("%s %q %q，期望 %s %q", got.Status, lastCode(got), got.NeedsVerification, c.status, c.verify)
			}
			if c.rollback && got.AfterRollback != model.PlanAfterRollbackWatching {
				t.Errorf("改回后再盯一段：%q", got.AfterRollback)
			}
		})
	}
}
