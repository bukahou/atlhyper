package actions

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// rolledBackService 一个有服务指标条件的方案，期满 P99 没回到平时、已改回；返回改回的时刻
func rolledBackService(t *testing.T) (*harness, *fakeServiceStats, *fakeTimeline, *model.ActionPlan, time.Time) {
	t.Helper()
	h, svc, p := serviceHarness(t, &apm.APMService{Name: "db-api", Namespace: "data", P99Ms: 450, SpanCount: 500})
	tl := h.withTimeline()
	h.setSnap(tracedSnapWith(2, "1Gi", "", time.Time{}))
	t1 := h.clock.Add(time.Minute)
	h.tickAt(t1)
	h.tickAt(t1.Add(10 * time.Minute))
	got := h.get(t, p.ID)
	if got.Status != model.PlanRolledBack || got.AfterRollback != model.PlanAfterRollbackWatching {
		t.Fatalf("改回去了、接着盯：%s %q", got.Status, got.AfterRollback)
	}
	h.setSnap(tracedSnapWith(2, "512Mi", "", time.Time{})) // 快照看到改回去的值
	return h, svc, tl, got, h.clock
}

// 改回去之后按同一套条件再盯一段：恢复了的写恢复了、不另发通知；还没恢复的写还没恢复、哪个服务、发通知；都不再动对象
func TestPlan_WatchesAgainAfterRollback(t *testing.T) {
	for name, c := range map[string]struct {
		p99      float64
		want     string
		code     string
		timeline string
		notified bool
	}{
		"恢复了":  {120, model.PlanAfterRollbackRecovered, model.PlanCodeRollbackRecovered, "plan_rollback_recovered", false},
		"还没恢复": {900, model.PlanAfterRollbackNotRecovered, model.PlanCodeRollbackNotRecovered, "plan_rollback_not_recovered", true},
	} {
		t.Run(name, func(t *testing.T) {
			h, svc, tl, p, back := rolledBackService(t)
			issued, windows := len(h.cmds.reqs), len(svc.windows)
			svc.stats = &apm.APMService{Name: "db-api", Namespace: "data", P99Ms: c.p99, SpanCount: 500}
			done := back.Add(time.Minute)
			h.tickAt(done) // 改回去的滚动完成
			h.tickAt(done.Add(9 * time.Minute))
			if got := h.get(t, p.ID); got.AfterRollback != model.PlanAfterRollbackWatching || len(svc.windows) != windows {
				t.Fatalf("还没盯满：%q", got.AfterRollback)
			}
			h.tickAt(done.Add(10 * time.Minute))
			h.tickAt(done.Add(20 * time.Minute)) // 下过结论就不再盯
			got := h.get(t, p.ID)
			if got.Status != model.PlanRolledBack || got.AfterRollback != c.want || lastCode(got) != c.code || len(h.cmds.reqs) != issued {
				t.Fatalf("状态仍是已改回、结果写清、不再下发：%s %q %q 多下发 %d", got.Status, got.AfterRollback, lastCode(got), len(h.cmds.reqs)-issued)
			}
			if w := svc.windows[windows:]; len(w) != 1 || !w[0][0].Equal(done) || !w[0][1].Equal(done.Add(10*time.Minute)) {
				t.Errorf("窗口 = 改回去的滚动完成起 10 分钟，只查一次：%v", w)
			}
			notices := h.activity.kinds()
			if n := countPrefix(notices, "plan_rollback_not_recovered/"); (n == 1) != c.notified || n > 1 || countPrefix(notices, "plan_rolled_back/") != 1 {
				t.Errorf("已改回只通知一次；还没恢复的再通知一次：%v", notices)
			}
			lines := tl.kinds(t)
			if countPrefix(lines, c.timeline+"/") != 1 || countPrefix(lines, "plan_rolled_back/") != 1 {
				t.Errorf("时间线记改回与之后的结果各一条：%v", lines)
			}
			last := got.Steps[len(got.Steps)-1]
			if c.notified && (len(last.Unmet) != 1 || last.Unmet[0].Service != "db-api" || *last.Unmet[0].Actual != 900) {
				t.Errorf("写清哪个服务没恢复：%+v", last.Unmet)
			}
		})
	}
}

func countPrefix(list []string, prefix string) int {
	n := 0
	for _, s := range list {
		if strings.HasPrefix(s, prefix) {
			n++
		}
	}
	return n
}

// 改回后没法判的几种：写「没法判」与原因，不写成恢复了，也发通知
func TestPlan_AfterRollbackUnjudged(t *testing.T) {
	const full = 10 * time.Minute
	for name, c := range map[string]struct {
		arrange func(t *testing.T, h *harness, svc *fakeServiceStats, back time.Time)
		at      time.Duration // 从改回去的滚动完成起
		code    string
	}{
		"请求太少": {func(_ *testing.T, _ *harness, svc *fakeServiceStats, _ time.Time) {
			svc.stats = &apm.APMService{Name: "db-api", Namespace: "data", P99Ms: 100, SpanCount: 3}
		}, full, model.PlanCodeTooFewRequests},
		"值又被别处改过": {func(_ *testing.T, h *harness, svc *fakeServiceStats, _ time.Time) {
			svc.stats = &apm.APMService{Name: "db-api", Namespace: "data", P99Ms: 100, SpanCount: 500}
			h.setSnap(tracedSnapWith(2, "2Gi", "", time.Time{}))
		}, full, model.PlanCodeChangedElsewhere},
		"改回的容器不在了": {func(_ *testing.T, h *harness, svc *fakeServiceStats, _ time.Time) {
			svc.stats = &apm.APMService{Name: "db-api", Namespace: "data", P99Ms: 100, SpanCount: 500}
			s := tracedSnapWith(2, "512Mi", "", time.Time{})
			s.Deployments[0].Template.Containers[0].Name = "other"
			h.setSnap(s)
		}, full, model.PlanCodeChangedElsewhere},
		"又有别的方案在动它": {func(t *testing.T, h *harness, svc *fakeServiceStats, back time.Time) {
			svc.stats = &apm.APMService{Name: "db-api", Namespace: "data", P99Ms: 100, SpanCount: 500}
			if err := h.db.ActionPlans.Create(context.Background(), &database.ActionPlan{ID: "plan-other", ClusterID: "c1", IncidentID: "inc-1", Source: "manual", ChangeJSON: `{"kind":"restart","target":{"kind":"Deployment","namespace":"data","name":"db"}}`,
				CriteriaJSON: "[]", WatchSeconds: 600, Status: model.PlanWatching, TargetKey: "data/deployment/db", CreatedAt: back, UpdatedAt: back},
				database.ActionPlanStep{At: back.Add(24 * time.Hour), Status: model.PlanWatching}); err != nil {
				t.Fatal(err)
			}
		}, time.Minute, model.PlanCodeChangedElsewhere},
		"对象不在了": {func(_ *testing.T, h *harness, _ *fakeServiceStats, _ time.Time) {
			h.setSnap(&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{}})
		}, time.Minute, model.PlanCodeTargetMissing},
		"一直读不到快照": {func(_ *testing.T, h *harness, _ *fakeServiceStats, _ time.Time) { h.setSnap(nil) }, full + noDataGrace, model.PlanCodeNoData},
	} {
		t.Run(name, func(t *testing.T) {
			h, svc, _, p, back := rolledBackService(t)
			done := back.Add(time.Minute)
			h.tickAt(done)
			c.arrange(t, h, svc, back)
			issued := len(h.cmds.reqs)
			h.tickAt(done.Add(c.at))
			got := h.get(t, p.ID)
			if got.Status != model.PlanRolledBack || got.AfterRollback != model.PlanAfterRollbackUnjudged || lastCode(got) != c.code || len(h.cmds.reqs) != issued {
				t.Fatalf("没法判、写原因、不下发：%s %q %q 多下发 %d", got.Status, got.AfterRollback, lastCode(got), len(h.cmds.reqs)-issued)
			}
			if countPrefix(h.activity.kinds(), "plan_rollback_unjudged/"+c.code) != 1 {
				t.Errorf("要人看，发通知：%v", h.activity.kinds())
			}
		})
	}
}

// 改回去之后控制器也可能还没处理到：先等，处理到了再盯满
func TestPlan_AfterRollbackWaitsForController(t *testing.T) {
	h, p := watchingKind(t, "Deployment")
	t0 := h.clock
	h.setSnap(kindSnap("Deployment", 1, "1Gi", 4, 4))
	h.tickAt(t0.Add(10 * time.Minute))
	if got := h.get(t, p.ID); got.Status != model.PlanRolledBack {
		t.Fatalf("前置：已改回：%s", got.Status)
	}
	back := h.clock
	h.setSnap(kindSnap("Deployment", 2, "512Mi", 5, 4)) // 改回去的设定还没处理到，计数还是旧的
	h.tickAt(back.Add(time.Minute))
	h.tickAt(back.Add(10 * time.Minute))
	if got := h.get(t, p.ID); got.AfterRollback != model.PlanAfterRollbackWatching {
		t.Fatalf("没处理到不判：%q %q", got.AfterRollback, lastCode(got))
	}
	h.setSnap(kindSnap("Deployment", 2, "512Mi", 5, 5))
	h.tickAt(back.Add(11 * time.Minute))
	h.tickAt(back.Add(21 * time.Minute))
	if got := h.get(t, p.ID); got.AfterRollback != model.PlanAfterRollbackRecovered {
		t.Errorf("处理到了、盯满：%q %q", got.AfterRollback, lastCode(got))
	}
}

// 主控重启后接着盯；接手时按「改回的指令已回报成功」记成已改回的同样要盯
func TestPlan_AfterRollbackSurvivesRestart(t *testing.T) {
	h := newHarness(t)
	p, cmdID := h.interruptedRollback(t)
	next, _ := h.restartedService(t, &fakeRecords{rows: map[string]*database.CommandHistory{cmdID: {CommandID: cmdID, Status: command.StatusSuccess}}})
	tickAndSettle(next)
	if got := h.get(t, p.ID); got.Status != model.PlanRolledBack || got.AfterRollback != model.PlanAfterRollbackWatching {
		t.Fatalf("接手记成已改回、接着盯：%s %q", got.Status, got.AfterRollback)
	}
	again, cmds := h.restartedService(t, nil) // 盯到一半又重启
	h.clock = h.clock.Add(time.Minute)
	h.setSnap(takenAt(deploySnap(2, "512Mi"), h.clock, false))
	tickAndSettle(again)
	h.clock = h.clock.Add(11 * time.Minute)
	h.setSnap(takenAt(deploySnap(2, "512Mi"), h.clock, false))
	tickAndSettle(again)
	if got := h.get(t, p.ID); got.AfterRollback != model.PlanAfterRollbackRecovered || len(cmds.reqs) != 0 {
		t.Errorf("接着盯完：%q %q", got.AfterRollback, lastCode(got))
	}
}

// 结论没写进库：下一轮再判再写，通知只发一次；升级前就已改回的（没有这一项）不去盯
func TestPlan_AfterRollbackConclusionRetried(t *testing.T) {
	h, svc, _, p, back := rolledBackService(t)
	svc.stats = &apm.APMService{Name: "db-api", Namespace: "data", P99Ms: 900, SpanCount: 500}
	done := back.Add(time.Minute)
	h.tickAt(done)
	fault := &failingTransition{ActionPlanRepository: h.svc.repo, left: 1}
	h.svc.repo = fault
	h.tickAt(done.Add(10 * time.Minute))
	if got := h.get(t, p.ID); got.AfterRollback != model.PlanAfterRollbackWatching || countPrefix(h.activity.kinds(), "plan_rollback_not_recovered/") != 0 {
		t.Fatalf("没写成就还在盯、不发通知：%q %v", got.AfterRollback, h.activity.kinds())
	}
	h.tickAt(done.Add(10*time.Minute + 30*time.Second))
	if got := h.get(t, p.ID); got.AfterRollback != model.PlanAfterRollbackNotRecovered || countPrefix(h.activity.kinds(), "plan_rollback_not_recovered/") != 1 {
		t.Errorf("下一轮写成、通知一次：%q %v", got.AfterRollback, h.activity.kinds())
	}
}

func TestPlan_OldRolledBackNotWatched(t *testing.T) {
	h, _, _, p, back := rolledBackService(t)
	if _, err := h.db.Conn.Exec(`UPDATE action_plans SET after_rollback = '' WHERE id = ?`, p.ID); err != nil {
		t.Fatal(err)
	}
	steps := len(p.Steps)
	h.tickAt(back.Add(time.Minute))
	h.tickAt(back.Add(30 * time.Minute))
	if got := h.get(t, p.ID); got.AfterRollback != "" || len(got.Steps) != steps {
		t.Errorf("没有这一项的不动：%q %+v", got.AfterRollback, got.Steps)
	}
}

// failingTransition 前 left 次改状态出错
type failingTransition struct {
	database.ActionPlanRepository
	left int
}

func (f *failingTransition) Transition(ctx context.Context, p *database.ActionPlan, from string, step database.ActionPlanStep) (bool, error) {
	if f.left > 0 {
		f.left--
		return false, errors.New("库忙")
	}
	return f.ActionPlanRepository.Transition(ctx, p, from, step)
}

// Conclude 写成结束状态时走这一条，故障相同
func (f *failingTransition) Conclude(ctx context.Context, row *database.ActionPlan, from string, step database.ActionPlanStep, rule database.PlanReceiptRule) (bool, error) {
	if f.left > 0 {
		f.left--
		return false, errors.New("库忙")
	}
	return f.ActionPlanRepository.Conclude(ctx, row, from, step, rule)
}

// 在盯改回后的结果时，同一对象上可以批准别的方案（不占「同一对象一个进行中」）
func TestPlan_AfterRollbackDoesNotBlockNewPlan(t *testing.T) {
	h, _, _, _, _ := rolledBackService(t)
	p := h.propose(t, restartChange())
	if got := h.approveAndWait(t, p.ID); got.Status != model.PlanWatching {
		t.Errorf("照常批准：%s %q", got.Status, lastCode(got))
	}
	if !slices.Contains(model.PlanOpenStatuses, model.PlanWatching) || slices.Contains(model.PlanOpenStatuses, model.PlanRolledBack) {
		t.Error("已改回算结束")
	}
}
