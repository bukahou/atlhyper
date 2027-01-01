package query

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
	"AtlHyper/model/metrics"
)

// baselineFunc 用函数当基线来源（引擎的 GetBaseline 就是基线状态管理器的 GetStates）
type baselineFunc func(clusterID, entityKey string) *aiops.EntityBaseline

func (f baselineFunc) GetBaseline(clusterID, entityKey string) *aiops.EntityBaseline {
	return f(clusterID, entityKey)
}

func nodeDetailStore() *querytest.MockStoreForOverview {
	return &querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": {
		ClusterID: "c1",
		Nodes:     []cluster.Node{{Summary: cluster.NodeSummary{Name: "node-a"}}},
		OTel:      &cluster.OTelSnapshot{MetricsNodes: []metrics.NodeMetrics{{NodeName: "node-a"}}},
	}}}
}

// 节点详情的学习进度：按节点图（键与节点历史曲线同一套）给，点数与门槛就是引擎基线里的；没有基线的那张图不给
func TestGetNodeDetail_BaselineLearningProgress(t *testing.T) {
	sm := baseline.NewStateManager(nil)
	key := aiops.EntityKey(aiops.ClusterScope, "node", "node-a")
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	feed := func(metric string, n int) {
		for i := range n {
			sm.UpdateAt("c1", []aiops.MetricDataPoint{{EntityKey: key, MetricName: metric, Value: 40}}, at.Add(time.Duration(i)*10*time.Second))
		}
	}
	feed("cpu_usage", 37)
	feed("memory_usage", aiops.ColdStartMinCount)
	feed("disk_usage", aiops.ColdStartMinCount+1)
	feed("psi_cpu", 5) // 节点详情上没有这张图

	q := NewOTelQuery(nodeDetailStore(), baselineFunc(sm.GetStates))
	detail, err := q.GetNodeDetail(context.Background(), "c1", "node-a")
	if err != nil || detail == nil {
		t.Fatalf("节点详情：%v %v", detail, err)
	}
	want := []model.NodeChartBaseline{
		{Chart: "cpu", Metric: "cpu_usage", Learning: true, Samples: 37, LearnAfter: aiops.ColdStartMinCount},
		{Chart: "memory", Metric: "memory_usage", Learning: true, Samples: int64(aiops.ColdStartMinCount), LearnAfter: aiops.ColdStartMinCount},
		{Chart: "disk", Metric: "disk_usage", Learning: false, Samples: int64(aiops.ColdStartMinCount) + 1, LearnAfter: aiops.ColdStartMinCount},
	}
	if len(detail.Baselines) != len(want) {
		t.Fatalf("学习进度：%+v，want %+v", detail.Baselines, want)
	}
	for i := range want {
		if detail.Baselines[i] != want[i] {
			t.Errorf("第 %d 张：%+v，want %+v", i, detail.Baselines[i], want[i])
		}
	}
	// 与引擎基线里的点数一致
	for _, b := range detail.Baselines {
		for _, s := range sm.GetStates("c1", key).States {
			if s.MetricName == b.Metric && s.Count != b.Samples {
				t.Errorf("%s：给的 %d 点，基线里 %d 点", b.Metric, b.Samples, s.Count)
			}
		}
	}
}

// 引擎没装、或这个节点还没有基线：空数组（不是 null）
func TestGetNodeDetail_BaselineLearningProgressEmpty(t *testing.T) {
	for name, q := range map[string]*OTelQuery{
		"没装引擎":  NewOTelQuery(nodeDetailStore(), nil),
		"还没有基线": NewOTelQuery(nodeDetailStore(), baselineFunc(baseline.NewStateManager(nil).GetStates)),
	} {
		detail, err := q.GetNodeDetail(context.Background(), "c1", "node-a")
		if err != nil || detail == nil || detail.Baselines == nil || len(detail.Baselines) != 0 {
			t.Errorf("%s：%+v %v", name, detail, err)
		}
	}
}
