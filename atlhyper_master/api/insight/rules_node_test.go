package insight

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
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
	if got.Tone != model.ToneWarn || got.Headline.Code != phrases.CodeNodeOK {
		t.Errorf("%+v", got)
	}
	if d := asJSON(t, got.Detail); d != `[{"code":"node.usage","params":{"cpuPct":0,"memoryPct":54}},{"code":"node.hardware","params":{"part":"disk_await"}}]` {
		t.Errorf("detail %s", d)
	}
}

// 硬件这一类没采到（没有装遥测、node-exporter 没回）：不说检查通过
func TestNodeInsight_HardwareNotChecked(t *testing.T) {
	v := view("node-1", model.ToneOK, model.NodeStatusOK, 44)
	v.Unavailable = []string{metrics.SectionHardware}
	got := nodeInsight(&v, nil, &model.HardwareHealthResponse{}, testNow)
	if d := asJSON(t, got.Detail); d != `[{"code":"node.usage","params":{"cpuPct":0,"memoryPct":44}}]` {
		t.Errorf("detail %s", d)
	}
}

// 头一分钟 CPU 还算不出来：只说内存，写明 CPU 还没有数，⛔ 不写「CPU 用了 0%」；没采到的不提
func TestNodeInsight_CPUPending(t *testing.T) {
	v := view("node-1", model.ToneOK, model.NodeStatusOK, 44)
	v.Pending = []string{metrics.SectionCPU}
	if d := nodeInsight(&v, nil, nil, testNow).Detail; d[0].Code != phrases.CodeNodeUsageCPUPending || asJSON(t, d[0].Params) != `{"memoryPct":44}` {
		t.Errorf("还没有数：%s", asJSON(t, d))
	}
	v.Pending, v.Unavailable = nil, []string{metrics.SectionCPU}
	if d := nodeInsight(&v, nil, nil, testNow).Detail; d[0].Code != phrases.CodeNodeMemoryUsage || asJSON(t, d[0].Params) != `{"memoryPct":44}` {
		t.Errorf("没采到：%s", asJSON(t, d))
	}
}

// 重启最多的点名之后：另外也重启过的单独说几个，其余没重启过的再说几个；已结束的 Pod 不算（与节点表的 Pod 数同一口径）
func TestNodeInsight_OthersRestartedCounted(t *testing.T) {
	v := view("node-4", model.ToneOK, model.NodeStatusOK, 44)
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

// 网卡断过：平时的那句不说「一切正常」；内存吃紧时接在后面；没断过、不知道时不提
func TestNodeInsight_NIC(t *testing.T) {
	at := testNow.Add(-time.Hour).UTC().Truncate(time.Second)
	dropped := model.NodeNICView{State: model.NICDropped, Drops: 2, NICs: []model.NICView{{Name: "eno1", State: model.NICDropped, Drops: 2, LastDropAt: &at}, {Name: "wlan0", State: model.NICUnlinked}}}
	want := `{"code":"node.nic_dropped","params":{"count":2,"lastAt":"` + at.Format(time.RFC3339) + `","nic":"eno1"}}`

	calm := view("node-03", model.ToneOK, model.NodeStatusOK, 54)
	calm.NIC = dropped
	if got := nodeInsight(&calm, nil, nil, testNow); got.Tone != model.ToneWarn || asJSON(t, got.Headline) != want {
		t.Errorf("平时：%s %s", got.Tone, asJSON(t, got.Headline))
	}
	tight := view("node-06", model.ToneCrit, model.NodeStatusMemoryTight, 93)
	tight.NIC = dropped
	if got := nodeInsight(&tight, nil, nil, testNow); got.Headline.Code != phrases.CodeNodeMemoryTight || len(got.Detail) == 0 || asJSON(t, got.Detail[0]) != want {
		t.Errorf("内存吃紧：%s %s", asJSON(t, got.Headline), asJSON(t, got.Detail))
	}
	calm.NIC = model.NodeNICView{State: model.NICDown, Drops: 1, NICs: []model.NICView{{Name: "eno2", State: model.NICDown, Drops: 1, LastDropAt: &at}}}
	if got := nodeInsight(&calm, nil, nil, testNow); got.Headline.Code != phrases.CodeNodeNICDown || got.Headline.Params["nic"] != "eno2" {
		t.Errorf("断着：%s", asJSON(t, got.Headline))
	}
	for _, state := range []model.NICState{model.NICSteady, model.NICUnknown} {
		calm.NIC = model.NodeNICView{State: state, NICs: []model.NICView{{Name: "eno1", State: state}}}
		if got := nodeInsight(&calm, nil, nil, testNow); got.Headline.Code != phrases.CodeNodeOK {
			t.Errorf("%s：%s", state, asJSON(t, got.Headline))
		}
	}
}
