package snapshot

import (
	"testing"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// 一路没查到不得抹掉别的几路：没查到的换成上一份的，查到了的留着这一轮的（空的也是）；没有上一份时不凭空造
func TestRestoreFailedFromPrev(t *testing.T) {
	prev := &cluster.OTelSnapshot{
		MetricsNodes: []metrics.NodeMetrics{{NodeName: "node-old"}}, MetricsSummary: &metrics.Summary{TotalNodes: 7},
		APMServices: []apm.APMService{{Name: "old"}}, RecentTraces: []apm.TraceSummary{{TraceId: "old"}},
	}
	fresh := &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "new"}}}
	failed := map[string]bool{cluster.OTelSignalNodeMetrics: true}
	restoreFailedFromPrev(fresh, prev, failed)
	if len(fresh.MetricsNodes) != 1 || fresh.MetricsNodes[0].NodeName != "node-old" || fresh.MetricsSummary.TotalNodes != 7 {
		t.Errorf("没查到的一路应沿用上一份：%+v %+v", fresh.MetricsNodes, fresh.MetricsSummary)
	}
	if len(fresh.APMServices) != 1 || fresh.APMServices[0].Name != "new" {
		t.Errorf("查到了的一路不得被上一份盖住：%+v", fresh.APMServices)
	}
	if fresh.RecentTraces != nil {
		t.Errorf("查到了、一条都没有的不沿用：%+v", fresh.RecentTraces)
	}

	first := &cluster.OTelSnapshot{}
	restoreFailedFromPrev(first, nil, failed) // 起来之后的第一轮：没有上一份
	if first.MetricsNodes != nil {
		t.Errorf("没有上一份时应照样空着：%+v", first.MetricsNodes)
	}
}
