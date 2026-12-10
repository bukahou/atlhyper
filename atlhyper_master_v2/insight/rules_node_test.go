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
	got := nodeInsight(&v, pods, &model.HardwareHealthResponse{}, testNow)
	if got.Tone != model.ToneCrit {
		t.Errorf("tone %s", got.Tone)
	}
	if h := asJSON(t, got.Headline); h != `{"code":"node.memory_tight","params":{"pct":93}}` {
		t.Errorf("headline %s", h)
	}
	if d := asJSON(t, got.Detail); d != `[{"code":"node.pressure_from","params":{"pod":"inventory-db-0"}},{"code":"node.pod_restarting","params":{"pod":"inventory-db-0","restarts":6}},{"code":"node.others_ok","params":{"count":2,"span":86400}},{"code":"node.hardware_ok","params":{}}]` {
		t.Errorf("detail %s", d)
	}
}

func TestNodeInsight_CalmWithHardware(t *testing.T) {
	v := view("node-03", model.ToneOK, model.NodeStatusOK, 54)
	got := nodeInsight(&v, []cluster.Pod{nodePod("a", "1Gi", 0)}, slowDiskHealth(), testNow)
	if got.Tone != model.ToneWarn || got.Headline.Code != CodeNodeOK {
		t.Errorf("%+v", got)
	}
	if d := asJSON(t, got.Detail); d != `[{"code":"node.usage","params":{"cpuPct":0,"memoryPct":54}},{"code":"node.hardware","params":{"part":"disk_await"}}]` {
		t.Errorf("detail %s", d)
	}
}

// 重启最多的点名之后：另外也重启过的单独说几个，其余没重启过的再说几个；已结束的 Pod 不算（与节点表的 Pod 数同一口径）
func TestNodeInsight_OthersRestartedCounted(t *testing.T) {
	v := view("archangel", model.ToneOK, model.NodeStatusOK, 44)
	done := nodePod("backup-job-x", "", 0)
	done.Status.Phase = "Succeeded"
	pods := []cluster.Pod{nodePod("cloudflared-1", "50Mi", 27), nodePod("cilium-1", "200Mi", 19), nodePod("rook-1", "100Mi", 10), nodePod("web-1", "80Mi", 0), nodePod("api-1", "70Mi", 0), done}
	got := nodeInsight(&v, pods, &model.HardwareHealthResponse{}, testNow)
	if d := asJSON(t, got.Detail); d != `[{"code":"node.usage","params":{"cpuPct":0,"memoryPct":44}},{"code":"node.pod_restarting","params":{"pod":"cloudflared-1","restarts":27}},{"code":"node.others_restarted","params":{"count":2,"span":86400}},{"code":"node.others_ok","params":{"count":2,"span":86400}},{"code":"node.hardware_ok","params":{}}]` {
		t.Errorf("detail %s", d)
	}

	// 都重启过：不说「其余没重启」
	all := []cluster.Pod{nodePod("a", "1Gi", 3), nodePod("b", "1Gi", 1)}
	if d := asJSON(t, nodeInsight(&v, all, &model.HardwareHealthResponse{}, testNow).Detail); d != `[{"code":"node.usage","params":{"cpuPct":0,"memoryPct":44}},{"code":"node.pod_restarting","params":{"pod":"a","restarts":3}},{"code":"node.others_restarted","params":{"count":1,"span":86400}},{"code":"node.hardware_ok","params":{}}]` {
		t.Errorf("都重启过 %s", d)
	}
}
