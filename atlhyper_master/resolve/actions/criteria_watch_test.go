package actions

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// serviceHarness 一个改内存的方案，事件里服务 db-api 出过延迟异常（平时 200 毫秒，上沿 260）；批准、执行完，进入观察
func serviceHarness(t *testing.T, stats *apm.APMService) (*harness, *fakeServiceStats, *model.ActionPlan) {
	t.Helper()
	h := newHarness(t)
	h.incidents.started = h.clock.Add(-time.Hour)
	h.setSnap(tracedSnap(2, "", time.Time{}))
	svc := &fakeServiceStats{stats: stats}
	h.svc.SetCriteriaSources(CriteriaSources{
		Signals:   fakeSignals{"inc-1": {{IncidentID: "inc-1", EntityKey: svcKey, Metric: "apm_high_p99_latency"}}},
		Baselines: fakeBaselines{svcKey: baseline("apm_p99_latency", 200, 400, 500)},
		Services:  svc,
	})
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	if p.Status != model.PlanWatching || p.WatchFrom != model.WatchFromRolloutDone {
		t.Fatalf("进入观察、从滚动完成起盯：%s %s", p.Status, p.WatchFrom)
	}
	return h, svc, p
}

func (h *harness) tickAt(at time.Time) {
	h.clock = at
	tickAndSettle(h.svc)
	h.svc.wg.Wait()
}

func countCode(p *model.ActionPlan, code string) int {
	n := 0
	for _, st := range p.Steps {
		if st.Code == code {
			n++
		}
	}
	return n
}

// 先等滚动完成（记一步），从那一刻起盯 10 分钟；期满时按「滚动完成到期满」现查一次服务指标，回到平时范围 → 达标
func TestPlan_ServiceCriteriaWatchFromRolloutDone(t *testing.T) {
	h, svc, p := serviceHarness(t, &apm.APMService{Name: "db-api", Namespace: "data", P99Ms: 240, SpanCount: 500})
	t0 := h.clock
	h.setSnap(tracedSnapWith(1, "1Gi", "", time.Time{})) // 滚动中：一个新 Pod 还没起来
	h.tickAt(t0.Add(time.Minute))
	if got := h.get(t, p.ID); countCode(got, model.PlanCodeRolloutDone) != 0 || got.Status != model.PlanWatching {
		t.Fatalf("还没滚动完：%s %+v", got.Status, got.Steps)
	}
	h.setSnap(tracedSnapWith(2, "1Gi", "", time.Time{}))
	t1 := t0.Add(2 * time.Minute)
	h.tickAt(t1)
	if got := h.get(t, p.ID); countCode(got, model.PlanCodeRolloutDone) != 1 || got.Status != model.PlanWatching {
		t.Fatalf("滚动完成记一步：%s %+v", got.Status, got.Steps)
	}
	h.tickAt(t1.Add(9 * time.Minute)) // 执行完已 11 分钟，但滚动完成才 9 分钟
	if got := h.get(t, p.ID); got.Status != model.PlanWatching || len(svc.windows) != 0 {
		t.Fatalf("滚动完成后还没满 10 分钟：%s，现查了 %d 次", got.Status, len(svc.windows))
	}
	h.tickAt(t1.Add(10 * time.Minute))
	got := h.get(t, p.ID)
	if got.Status != model.PlanSucceeded || lastCode(got) != model.PlanCodeCriteriaMet {
		t.Fatalf("P99 240 ≤ 260：%s %q", got.Status, lastCode(got))
	}
	if len(svc.windows) != 1 || !svc.windows[0][0].Equal(t1) || !svc.windows[0][1].Equal(t1.Add(10*time.Minute)) {
		t.Errorf("判定窗口 = 滚动完成到期满，只查一次：%v", svc.windows)
	}
}

// 判定窗口里请求太少：记「数据不够」，不改回
func TestPlan_ServiceCriteriaTooFewRequests(t *testing.T) {
	h, _, p := serviceHarness(t, &apm.APMService{Name: "db-api", Namespace: "data", P99Ms: 900, SpanCount: 12})
	h.setSnap(tracedSnapWith(2, "1Gi", "", time.Time{}))
	t1 := h.clock.Add(time.Minute)
	h.tickAt(t1)
	before := len(h.cmds.reqs)
	h.tickAt(t1.Add(10 * time.Minute))
	got := h.get(t, p.ID)
	if got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeTooFewRequests || len(h.cmds.reqs) != before {
		t.Errorf("数据不够、不改回：%s %q，下发 %d 条", got.Status, lastCode(got), len(h.cmds.reqs)-before)
	}
}

// 期满没回到平时范围：自动改回
func TestPlan_ServiceCriteriaNotMetRollsBack(t *testing.T) {
	h, _, p := serviceHarness(t, &apm.APMService{Name: "db-api", Namespace: "data", P99Ms: 450, SpanCount: 500})
	h.setSnap(tracedSnapWith(2, "1Gi", "", time.Time{}))
	t1 := h.clock.Add(time.Minute)
	h.tickAt(t1)
	h.tickAt(t1.Add(10 * time.Minute))
	if got := h.get(t, p.ID); got.Status != model.PlanRolledBack {
		t.Errorf("P99 450 > 260 → 改回：%s %q", got.Status, lastCode(got))
	}
}

// 执行完成后 10 分钟一直没滚动完：按期满判，可用副本没达标 → 改回；没查服务指标
func TestPlan_RolloutNeverDone(t *testing.T) {
	h, svc, p := serviceHarness(t, &apm.APMService{Name: "db-api", Namespace: "data", P99Ms: 100, SpanCount: 500})
	h.setSnap(tracedSnapWith(1, "1Gi", "", time.Time{}))
	t0 := h.clock
	h.tickAt(t0.Add(5 * time.Minute))
	h.tickAt(t0.Add(10 * time.Minute))
	if got := h.get(t, p.ID); got.Status != model.PlanRolledBack || len(svc.windows) != 0 {
		t.Errorf("一直没滚动完 → 改回、不查服务：%s，查了 %d 次", got.Status, len(svc.windows))
	}
}

// 内存超限随时可判：执行完成后有容器因内存超限被终止 → 立刻改回（不等期满）
func TestPlan_OOMKillFailsEarly(t *testing.T) {
	h := newHarness(t)
	h.incidents.started = h.clock.Add(-time.Hour)
	h.setSnap(tracedSnap(2, "OOMKilled", h.clock.Add(-time.Minute)))
	h.svc.SetCriteriaSources(CriteriaSources{Signals: fakeSignals{}, Baselines: fakeBaselines{}, Services: &fakeServiceStats{}})
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	if findCriterion(p, model.CriterionOOMKills) == nil {
		t.Fatalf("要有「不再被 OOM 杀」：%+v", p.Criteria)
	}
	t0 := h.clock
	h.setSnap(tracedSnapWith(2, "1Gi", "OOMKilled", t0.Add(30*time.Second)))
	h.tickAt(t0.Add(time.Minute))
	if got := h.get(t, p.ID); got.Status != model.PlanRolledBack {
		t.Errorf("观察期内又被 OOM 杀 → 立刻改回：%s %q", got.Status, lastCode(got))
	}
}

// oomPlanWatching 一个改内存、要「不再被 OOM 杀」的方案（没有服务条件，从执行完成起盯）；批准、执行完，进入观察
func oomPlanWatching(t *testing.T) (*harness, *model.ActionPlan) {
	t.Helper()
	h := newHarness(t)
	h.incidents.started = h.clock.Add(-time.Hour)
	h.setSnap(tracedSnap(2, "OOMKilled", h.clock.Add(-time.Minute)))
	h.svc.SetCriteriaSources(CriteriaSources{Signals: fakeSignals{}, Baselines: fakeBaselines{}, Services: &fakeServiceStats{}})
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	if p.Status != model.PlanWatching || findCriterion(p, model.CriterionOOMKills) == nil {
		t.Fatalf("进入观察、要有「不再被 OOM 杀」：%s %+v", p.Status, p.Criteria)
	}
	return h, p
}

// rolledSnap 改完内存、两个副本都可用；对象的 Pod 在 created 那一刻建的，没有容器被终止过
func rolledSnap(created time.Time) *cluster.ClusterSnapshot {
	s := tracedSnapWith(2, "1Gi", "", time.Time{})
	s.Pods[0].Summary.CreatedAt = created
	return s
}

// 滚动完成之后对象的 Pod 又被删掉重建：之前的容器结束记录看不到，「没有被 OOM 杀」判看不全 ——
// 期满不判通过，顺延 noDataGrace 后记失败（原因：重建过，看不全），不改回
func TestPlan_PodRebuiltAfterRolloutIsPartial(t *testing.T) {
	h, p := oomPlanWatching(t)
	t0 := h.clock
	h.setSnap(rolledSnap(t0.Add(20 * time.Second))) // 这次改动滚动出来的新 Pod
	h.tickAt(t0.Add(time.Minute))
	if got := h.get(t, p.ID); countCode(got, model.PlanCodeRolloutDone) != 1 || got.Status != model.PlanWatching {
		t.Fatalf("不论从哪起盯，滚动完成都记一步：%s %+v", got.Status, got.Steps)
	}
	h.setSnap(rolledSnap(t0.Add(3 * time.Minute))) // 滚动完成之后又被删掉重建
	before := len(h.cmds.reqs)
	h.tickAt(t0.Add(10 * time.Minute))
	if got := h.get(t, p.ID); got.Status != model.PlanWatching {
		t.Fatalf("期满看不全不判通过，先顺延：%s %q", got.Status, lastCode(got))
	}
	h.tickAt(t0.Add(10*time.Minute + noDataGrace))
	got := h.get(t, p.ID)
	if got.Status != model.PlanFailed || lastCode(got) != model.PlanCodePodsRebuilt || len(h.cmds.reqs) != before {
		t.Errorf("顺延后仍看不全 → 记失败、不改回：%s %q，下发 %d 条", got.Status, lastCode(got), len(h.cmds.reqs)-before)
	}
}

// 阳性对照：只有这次改动滚动出来的新 Pod（建在滚动完成之前）→ 照常判，期满没被 OOM 杀 → 达标
func TestPlan_OwnRolloutPodsJudgedNormally(t *testing.T) {
	h, p := oomPlanWatching(t)
	t0 := h.clock
	h.setSnap(rolledSnap(t0.Add(20 * time.Second)))
	h.tickAt(t0.Add(time.Minute))
	h.tickAt(t0.Add(10 * time.Minute))
	if got := h.get(t, p.ID); got.Status != model.PlanSucceeded || lastCode(got) != model.PlanCodeCriteriaMet {
		t.Errorf("自己滚动出来的新 Pod 不算重建：%s %q", got.Status, lastCode(got))
	}
}

// 重建之后看得到的结束记录已经没达标：照常提前判没达标（看不全只挡「通过」）
func TestPlan_PodRebuiltButTerminationSeenFailsEarly(t *testing.T) {
	h, p := oomPlanWatching(t)
	t0 := h.clock
	h.setSnap(rolledSnap(t0.Add(20 * time.Second)))
	h.tickAt(t0.Add(time.Minute))
	s := tracedSnapWith(2, "1Gi", "OOMKilled", t0.Add(4*time.Minute))
	s.Pods[0].Summary.CreatedAt = t0.Add(3 * time.Minute)
	h.setSnap(s)
	h.tickAt(t0.Add(5 * time.Minute))
	if got := h.get(t, p.ID); got.Status != model.PlanRolledBack {
		t.Errorf("看得到的内存超限照样提前改回：%s %q", got.Status, lastCode(got))
	}
}
