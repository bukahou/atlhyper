package capacity

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/intake/agentquery"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

// 手动重算一项：只改写这一项（别的照旧），按最新的每天最大值；一分钟内同一集群的几次重算共用一次 Agent 查询
func TestRefreshForecast_OnlyThatItem(t *testing.T) {
	agent := &fakeAgent{daily: &metrics.CapacityDaily{
		Nodes: []metrics.NodeMemoryDay{
			{Node: "worker-1", Day: today.Format(dayLayout), MaxPct: 70, TotalBytes: 8 << 30},
			{Node: "worker-2", Day: today.Format(dayLayout), MaxPct: 90, TotalBytes: 8 << 30},
		},
		Volumes: []metrics.VolumeDay{},
	}}
	s, repo := newTestService(agent, nil)
	ctx := context.Background()
	yesterday := today.AddDate(0, 0, -1).Format(dayLayout)
	for _, node := range []string{"worker-1", "worker-2"} {
		key := model.CapacityKindNodeMemory + ":" + node
		_ = s.save(ctx, "c1", kindForecast, key, today.AddDate(0, 0, -1), model.CapacityForecastDetail{
			Item:    model.CapacityForecast{Key: key, Kind: model.CapacityKindNodeMemory, Subject: model.CapacitySubject{Name: node}},
			History: []model.CapacityPoint{{Day: yesterday, Value: 40}}})
	}
	before := repo.rows["c1|forecast|node_memory:worker-2"].ResultJSON

	s.SetEarlierDays(storedMachine{from: today.AddDate(0, 0, -60), asked: &[]string{}})
	d, err := s.RefreshForecast(ctx, "c1", "node_memory:worker-1")
	if err == nil && (d.Earlier == nil || len(d.Earlier.Points) == 0) {
		t.Errorf("重算后也带着更早的历史：%+v", d.Earlier)
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(d.History) != 2 || d.History[1].Value != 70 || d.Item.NowPct != 70 || d.ComputedAt == "" {
		t.Errorf("这一项按最新的每天最大值重算：%+v", d)
	}
	var stored model.CapacityForecastDetail
	_ = json.Unmarshal([]byte(repo.rows["c1|forecast|node_memory:worker-1"].ResultJSON), &stored)
	if len(stored.History) != 2 {
		t.Errorf("重算的结果存回去：%+v", stored)
	}
	if repo.rows["c1|forecast|node_memory:worker-2"].ResultJSON != before {
		t.Error("别的项不动（即使这次查询里有它的新数）")
	}
	if _, ok := repo.rows["c1|rightsizing|all"]; ok {
		t.Error("不算「申请的和实际用的」")
	}

	if _, err := s.RefreshForecast(ctx, "c1", "node_memory:worker-2"); err != nil {
		t.Fatal(err)
	}
	if len(agent.subs) != 1 || agent.subs[0] != command.MetricsCapacityDaily {
		t.Errorf("一分钟内同一集群只经 Agent 查一次每天的最大值：%v", agent.subs)
	}

	if _, err := s.RefreshForecast(ctx, "c1", "pod_slots"); !errors.Is(err, model.ErrCapacityNotFound) {
		t.Errorf("没算过的项：%v", err)
	}
	if _, err := s.RefreshForecast(ctx, "c1", "volume:nope:x"); !errors.Is(err, model.ErrCapacityNotFound) {
		t.Errorf("没有这一项：%v", err)
	}
}

// 集群申请量只看快照，不经 Agent
func TestRefreshForecast_PodSlotsFromSnapshot(t *testing.T) {
	agent := &fakeAgent{fail: true}
	s, _ := newTestService(agent, nil)
	ctx := context.Background()
	_ = s.save(ctx, "c1", kindForecast, model.CapacityKindPodSlots, today, model.CapacityForecastDetail{
		Item: model.CapacityForecast{Key: model.CapacityKindPodSlots, Kind: model.CapacityKindPodSlots}})
	d, err := s.RefreshForecast(ctx, "c1", model.CapacityKindPodSlots)
	if err != nil || d.Item.NowPct != 37.5 || len(agent.subs) != 0 {
		t.Errorf("%+v %v %v", d, err, agent.subs)
	}
}

// Agent 查不到时报错（带 Agent 的失败类别），已有的结果不动
func TestRefreshForecast_AgentFailed(t *testing.T) {
	agent := &fakeAgent{fail: true}
	s, repo := newTestService(agent, nil)
	ctx := context.Background()
	key := model.CapacityKindNodeMemory + ":worker-1"
	_ = s.save(ctx, "c1", kindForecast, key, today, model.CapacityForecastDetail{Item: model.CapacityForecast{Key: key, Kind: model.CapacityKindNodeMemory}})
	before := repo.rows["c1|forecast|"+key].ResultJSON
	_, err := s.RefreshForecast(ctx, "c1", key)
	var agentErr *agentquery.AgentError
	if !errors.As(err, &agentErr) {
		t.Errorf("Agent 失败：%v", err)
	}
	if repo.rows["c1|forecast|"+key].ResultJSON != before {
		t.Error("失败时已有的结果不动")
	}
}
