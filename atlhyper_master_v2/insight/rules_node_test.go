package insight

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

func nodePod(name, mem string, restarts int32) cluster.Pod {
	return cluster.Pod{Summary: cluster.PodSummary{Name: name}, Status: cluster.PodStatus{MemoryUsage: mem, Restarts: restarts}}
}

func TestNodeInsight_MemoryTight(t *testing.T) {
	v := view("node-06", model.ToneCrit, model.NodeStatusMemoryTight, 93.04)
	pods := []cluster.Pod{nodePod("inventory-db-0", "3.1Gi", 6), nodePod("search-index-0", "2Gi", 0), nodePod("checkout-1", "1Gi", 0)}
	got := nodeInsight(&v, pods, &model.HardwareHealthResponse{})
	if got.Tone != model.ToneCrit {
		t.Errorf("tone %s", got.Tone)
	}
	if h := asJSON(t, got.Headline); h != `{"code":"node.memory_tight","params":{"pct":93}}` {
		t.Errorf("headline %s", h)
	}
	if d := asJSON(t, got.Detail); d != `[{"code":"node.pressure_from","params":{"pod":"inventory-db-0"}},{"code":"node.pod_restarting","params":{"pod":"inventory-db-0","restarts":6}},{"code":"node.others_ok","params":{"count":2}},{"code":"node.hardware_ok","params":{}}]` {
		t.Errorf("detail %s", d)
	}
}

func TestNodeInsight_CalmWithHardware(t *testing.T) {
	v := view("node-03", model.ToneOK, model.NodeStatusOK, 54)
	got := nodeInsight(&v, []cluster.Pod{nodePod("a", "1Gi", 0)}, slowDiskHealth())
	if got.Tone != model.ToneWarn || got.Headline.Code != CodeNodeOK {
		t.Errorf("%+v", got)
	}
	if d := asJSON(t, got.Detail); d != `[{"code":"node.usage","params":{"cpuPct":0,"memoryPct":54}},{"code":"node.hardware","params":{"part":"disk_await"}}]` {
		t.Errorf("detail %s", d)
	}
}
