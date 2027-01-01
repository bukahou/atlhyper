package enricher

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// withNIC 给快照里的节点（没有就加上）装一块网卡；drops 是相对这一轮起点断开的分钟数
func withNIC(snap *cluster.ClusterSnapshot, node string, carrier *metrics.NetworkCarrier, drops ...int) *cluster.ClusterSnapshot {
	if carrier != nil {
		for _, m := range drops {
			at := resRound.Add(time.Duration(m) * time.Minute)
			carrier.Recent = append(carrier.Recent, metrics.CarrierDrop{At: at, After: at.Add(-15 * time.Second), Times: 1})
			carrier.Drops++
		}
	}
	nics := []metrics.NodeNetwork{{Interface: "eno1", Up: true, Carrier: carrier}, {Interface: "wlan0", Carrier: fullDay()}, {Interface: "cilium_host", Up: true}}
	for i := range snap.OTel.MetricsNodes {
		if snap.OTel.MetricsNodes[i].NodeName == node {
			snap.OTel.MetricsNodes[i].Networks = nics
			return snap
		}
	}
	snap.OTel.MetricsNodes = append(snap.OTel.MetricsNodes, metrics.NodeMetrics{NodeName: node, Networks: nics})
	return snap
}

func fullDay() *metrics.NetworkCarrier {
	return &metrics.NetworkCarrier{WindowSeconds: 86400, From: resRound.Add(-23 * time.Hour)}
}

func nodesTextOf(snap *cluster.ClusterSnapshot, entities []*database.AIOpsIncidentEntity) string {
	return gatherResources(context.Background(), resourceInput{entities: entities, round: resRound, now: resRound.Add(10 * time.Minute), snap: snap, podSeries: &fakePodSeries{}}).renderNodes(time.UTC)
}

// 事件对象所在的节点：这段时间断过写次数与时刻，没断过、不知道各有说法
func TestNodeNIC_OnIncidentNode(t *testing.T) {
	down := fullDay()
	since := resRound.Add(-time.Minute)
	down.DownSince = &since
	partial := &metrics.NetworkCarrier{WindowSeconds: 86400, From: resRound.Add(-time.Hour)}
	loose := fullDay()
	loose.Drops, loose.Recent = 1, []metrics.CarrierDrop{{At: resRound.Add(-2 * time.Minute), After: resRound.Add(-7 * time.Minute), Times: 1}}
	for name, c := range map[string]struct {
		snap *cluster.ClusterSnapshot
		want string
	}{
		"断过":        {withNIC(resourceSnapshot(), "n1", fullDay(), -300, -8, -3), "- 网卡：eno1 在这段时间断过 2 次（2026-12-08T01:52:00+00:00、2026-12-08T01:57:00+00:00）\n"},
		"断开还没连回来":   {withNIC(resourceSnapshot(), "n1", down, -1), "- 网卡：eno1 在这段时间断过 1 次（2026-12-08T01:59:00+00:00），到现在还没连回来\n"},
		"断着时采不到":    {withNIC(resourceSnapshot(), "n1", loose), "- 网卡：eno1 在这段时间断过 1 次（2026-12-08T01:53:00+00:00 – 2026-12-08T01:58:00+00:00 之间）\n"},
		"没断过":       {withNIC(resourceSnapshot(), "n1", fullDay(), -300), "- 网卡：这段时间没断过\n"},
		"这一段只有后半有数": {withNIC(resourceSnapshot(), "n1", partial), "- 网卡：2026-12-08T01:00:00+00:00 起没断过，更早的没有数据、不知道\n"},
		"没有数据":      {withNIC(resourceSnapshot(), "n1", nil), "- 网卡：这段时间断没断过不知道（没有网卡断开的数据）\n"},
		"旧版 Agent":  {resourceSnapshot(), "- 网卡：这段时间断没断过不知道（没有网卡断开的数据）\n"},
	} {
		if got := nodesTextOf(c.snap, podEntities("cache-0")); !strings.Contains(got+"\n", c.want) {
			t.Errorf("%s：缺 %q：\n%s", name, c.want, got)
		}
	}
	// 内存、CPU 拿不到时网卡照写
	bare := withNIC(resourceSnapshot(), "n1", fullDay(), -3)
	bare.OTel.NodeMetricsSeries = nil
	if got := nodesTextOf(bare, podEntities("cache-0")); !strings.Contains(got, "eno1 在这段时间断过 1 次") {
		t.Errorf("资源数据拿不到时网卡照写：\n%s", got)
	}
}

// 别的节点这段时间断过也写出来：事件对象不在那台上、或事件里没有 Pod 与节点（服务的事件）时，调查也看得到
func TestNodeNIC_OtherNodes(t *testing.T) {
	const n2 = "节点：n2 的 eno1 断过 1 次（2026-12-08T01:57:00+00:00）"
	snap := withNIC(withNIC(resourceSnapshot(), "n1", fullDay()), "n2", fullDay(), -3)
	if got := nodesTextOf(snap, podEntities("cache-0")); !strings.Contains(got, "这段时间网卡断过的其他"+n2) || !strings.Contains(got, "- 网卡：这段时间没断过") {
		t.Errorf("缺别的节点：\n%s", got)
	}
	service := []*database.AIOpsIncidentEntity{{EntityKey: "shop/service/checkout", Role: "root_cause"}}
	if got := nodesTextOf(snap, service); got != "这段时间网卡断过的"+n2 {
		t.Errorf("服务的事件：%q", got)
	}
	quiet := withNIC(withNIC(resourceSnapshot(), "n1", fullDay()), "n2", fullDay(), -300)
	if got := nodesTextOf(quiet, service); got != "" {
		t.Errorf("都没断过时不多写一节：%q", got)
	}
}
