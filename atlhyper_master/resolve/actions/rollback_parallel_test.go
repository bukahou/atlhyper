package actions

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// twoDeploys 两个对象（db、cache）各可用 available 个副本、内存上限 1Gi（方案设的值）
func twoDeploys(available int32) *cluster.ClusterSnapshot {
	s := deploySnap(available, "1Gi")
	other := deploySnap(available, "1Gi").Deployments[0]
	other.Summary.Name = "cache"
	s.Deployments = append(s.Deployments, other)
	return s
}

// 一个方案在等改回去的结果（最长 60 秒）时，别的方案照常判、照常改回；等的方案在结果回来之前不再下发第二次
func TestTick_RollbackWaitDoesNotHoldOtherPlans(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	before := twoDeploys(2)
	for i := range before.Deployments {
		before.Deployments[i].Template.Containers[0].Limits = map[string]string{"memory": "512Mi"}
	}
	h.setSnap(before)
	var ids []string
	for _, name := range []string{"db", "cache"} {
		p, err := h.svc.ProposeChange(ctx, "c1", model.PlanSourceCapacity, memChangeOf(name, "1Gi"), "alice")
		if err != nil {
			t.Fatal(err)
		}
		if got := h.approveAndWait(t, p.ID); got.Status != model.PlanWatching {
			t.Fatalf("前提：%s 观察中：%s", name, got.Status)
		}
		ids = append(ids, p.ID)
	}
	h.setSnap(twoDeploys(1)) // 都没达标：都要改回
	h.clock = h.clock.Add(11 * time.Minute)
	h.cmds.mu.Lock()
	h.cmds.block = true // 改回去的结果一直不来
	issued := len(h.cmds.reqs)
	h.cmds.mu.Unlock()
	rolledBack := func() int {
		h.cmds.mu.Lock()
		defer h.cmds.mu.Unlock()
		return len(h.cmds.reqs) - issued
	}

	start := time.Now()
	round := make(chan struct{})
	go func() { h.svc.tick(); close(round) }()
	select {
	case <-round:
		t.Logf("改回去的结果一直不来，这一轮用了 %v，下发了 %d 条改回", time.Since(start).Round(time.Millisecond), rolledBack())
	case <-time.After(2 * time.Second):
		t.Errorf("这一轮停在等改回去的结果上，只下发了 %d 条改回", rolledBack())
	}
	if n := rolledBack(); n != 2 {
		t.Errorf("两个方案都该改回：下发了 %d 条", n)
	}
	for _, id := range ids {
		if got := h.get(t, id); got.Status != model.PlanRollingBack {
			t.Errorf("在等结果的应是改回去中：%s", got.Status)
		}
		if !h.svc.isRunning(id) {
			t.Error("等结果期间应占着执行权：观察循环不碰它")
		}
	}
	// 下一轮：还在等的不碰
	again := make(chan struct{})
	go func() { h.svc.tick(); close(again) }()
	select {
	case <-again:
	case <-time.After(2 * time.Second):
	}
	if n := rolledBack(); n != 2 {
		t.Errorf("还在等结果时又下发了：一共 %d 条", n)
	}
	h.svc.Stop()
}
