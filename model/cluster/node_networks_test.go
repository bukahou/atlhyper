package cluster

import (
	"testing"

	"AtlHyper/model/metrics"
)

// 不知道时给 nil：没有快照、没有监控数据、没有这台节点
func TestNodeNetworks(t *testing.T) {
	snap := &ClusterSnapshot{OTel: &OTelSnapshot{MetricsNodes: []metrics.NodeMetrics{
		{NodeName: "node-1", Networks: []metrics.NodeNetwork{{Interface: "eno1"}}},
		{NodeName: "node-2", Networks: []metrics.NodeNetwork{}},
	}}}
	if got := snap.NodeNetworks("node-1"); len(got) != 1 || got[0].Interface != "eno1" {
		t.Errorf("node-1 的网卡 %v", got)
	}
	if got := snap.NodeNetworks("node-2"); got == nil {
		t.Error("读到了、一块都没有的不是 nil")
	}
	var none *ClusterSnapshot
	for name, got := range map[string][]metrics.NodeNetwork{"没有快照": none.NodeNetworks("node-1"), "没有监控数据": (&ClusterSnapshot{}).NodeNetworks("node-1"), "没有这台": snap.NodeNetworks("node-9")} {
		if got != nil {
			t.Errorf("%s：%v", name, got)
		}
	}
}
