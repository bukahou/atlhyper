package query

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

// 正常跑完的任务（Succeeded）不算「没就绪」：不进分母，集群健康也不因它们变差。失败的、排着的照算
func TestGetOverview_FinishedPodsAreNotUnready(t *testing.T) {
	for name, c := range map[string]struct {
		phases  map[string]int
		percent float64
		status  string
	}{
		"跑着的加上跑完的定时任务": {map[string]int{"Running": 149, "Succeeded": 29}, 100, model.HealthHealthy},
		"另有排着的":        {map[string]int{"Running": 3, "Succeeded": 40, "Pending": 1}, 75, model.HealthDegraded},
		"另有失败的":        {map[string]int{"Running": 1, "Succeeded": 40, "Failed": 1}, 50, model.HealthUnhealthy},
		"只剩跑完的":        {map[string]int{"Succeeded": 3}, 100, model.HealthHealthy},
		"一个 Pod 都没有":   {nil, 0, model.HealthUnhealthy},
	} {
		snap := &cluster.ClusterSnapshot{Nodes: []cluster.Node{{Summary: cluster.NodeSummary{Name: "node-1"}}}}
		for phase, n := range c.phases {
			for range n {
				snap.Pods = append(snap.Pods, cluster.Pod{Status: cluster.PodStatus{Phase: phase}})
			}
		}
		snap.Summary = snap.GenerateSummary()
		snap.Summary.ReadyNodes = 1
		o, err := (&OverviewQuery{store: &querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{"c": snap}}}).GetOverview(context.Background(), "c")
		if err != nil {
			t.Fatal(err)
		}
		if h := o.Cards.ClusterHealth; h.PodReadyPercent != c.percent || h.Status != c.status || h.PodReadyStatus != c.status {
			t.Errorf("%s：就绪 %v%%、%s %s，应为 %v%%、%s", name, h.PodReadyPercent, h.Status, h.Reason, c.percent, c.status)
		}
		if p := o.Workloads.PodStatus; p.Total != len(snap.Pods) || p.Succeeded != c.phases["Succeeded"] {
			t.Errorf("%s：各种状态的个数照旧全算：%+v", name, p)
		}
	}
}
