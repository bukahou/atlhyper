package query

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

var nicNow = time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)

// nicOf 一块看满 24 小时的网卡，drops 是断开的时刻（新的在后）
func nicOf(name string, up bool, drops ...time.Time) metrics.NodeNetwork {
	c := &metrics.NetworkCarrier{WindowSeconds: 86400, From: nicNow.Add(-24 * time.Hour), Drops: len(drops)}
	for _, at := range drops {
		c.Recent = append(c.Recent, metrics.CarrierDrop{At: at, After: at.Add(-15 * time.Second), Times: 1})
	}
	if !up && len(drops) > 0 {
		c.DownSince = &drops[len(drops)-1]
	}
	return metrics.NodeNetwork{Interface: name, Up: up, Carrier: c}
}

func nicViewOf(nics ...metrics.NodeNetwork) model.NodeNICView {
	return nodeNICView(&metrics.NodeMetrics{NodeName: "node-1", Timestamp: nicNow, Networks: nics})
}

func TestNodeNICView_States(t *testing.T) {
	at := nicNow.Add(-9 * time.Minute)
	unknown := metrics.NodeNetwork{Interface: "eno1", Up: true}
	cases := []struct {
		name  string
		got   model.NodeNICView
		state model.NICState
		tone  model.Tone
		drops int
	}{
		{"没断过", nicViewOf(nicOf("eno1", true)), model.NICSteady, model.ToneOK, 0},
		{"断过两次", nicViewOf(nicOf("eno1", true, at.Add(-time.Hour), at)), model.NICDropped, model.ToneWarn, 2},
		{"断着", nicViewOf(nicOf("eno1", true), nicOf("eno2", false, at)), model.NICDown, model.ToneWarn, 1},
		{"没有数据是不知道，不是没断过", nicViewOf(unknown), model.NICUnknown, model.ToneUnknown, 0},
		{"没在用的网卡不算", nicViewOf(nicOf("wlan0", false), nicOf("eno1", true)), model.NICSteady, model.ToneOK, 0},
		{"没在用的有数据、在用的没有：不知道", nicViewOf(nicOf("wlan0", false), unknown), model.NICUnknown, model.ToneUnknown, 0},
		{"在用的两块里有一块没有数据：不知道", nicViewOf(nicOf("eno1", true), metrics.NodeNetwork{Interface: "eno2", Up: true}), model.NICUnknown, model.ToneUnknown, 0},
		{"全都没连上", nicViewOf(nicOf("wlan0", false)), model.NICUnlinked, model.ToneOK, 0},
		{"只有虚拟接口、或一块都没采到", nicViewOf(metrics.NodeNetwork{Interface: "cilium_host", Up: true}), model.NICUnknown, model.ToneUnknown, 0},
	}
	for _, c := range cases {
		if c.got.State != c.state || c.got.Tone != c.tone || c.got.Drops != c.drops {
			t.Errorf("%s：%+v", c.name, c.got)
		}
	}
	if v := cases[1].got; v.WindowHours != 24 || v.NICs[0].LastDropAt == nil || !v.NICs[0].LastDropAt.Equal(at) || v.NICs[0].LastDropBefore != nil || v.NICs[0].CountedFrom != nil {
		t.Errorf("最近一次的时刻、看多长：%+v", v)
	}
	if v := cases[4].got; len(v.NICs) != 2 || v.NICs[0].Name != "eno1" || v.NICs[1].State != model.NICUnlinked {
		t.Errorf("在用的在前：%+v", v.NICs)
	}
	if v := cases[8].got; v.NICs == nil || len(v.NICs) != 0 || v.WindowHours != 0 {
		t.Errorf("虚拟接口不列：%+v", v)
	}
}

func TestNodeNICView_PartialAndLoose(t *testing.T) {
	nic := nicOf("eno1", true)
	nic.Carrier.From = nicNow.Add(-2 * time.Hour)
	nic.Carrier.Drops = 1
	nic.Carrier.Recent = []metrics.CarrierDrop{{At: nicNow.Add(-50 * time.Minute), After: nicNow.Add(-time.Hour), Times: 1}}
	v := nicViewOf(nic).NICs[0]
	if v.CountedFrom == nil || !v.CountedFrom.Equal(nic.Carrier.From) {
		t.Errorf("两小时前才有数：%+v", v)
	}
	if !v.LastDropAt.Equal(nicNow.Add(-time.Hour)) || v.LastDropBefore == nil || !v.LastDropBefore.Equal(nicNow.Add(-50*time.Minute)) {
		t.Errorf("断着时采不到，时刻写成一段：%+v", v)
	}
}

// 节点列表与节点详情都带着它
func TestListNodeMetricsViews_NIC(t *testing.T) {
	views := nodeViews(t, metrics.NodeMetrics{NodeName: "node-1", Timestamp: nicNow, Networks: []metrics.NodeNetwork{nicOf("eno1", true, nicNow.Add(-time.Hour))}})
	if views[0].NIC.State != model.NICDropped || views[0].NIC.Drops != 1 {
		t.Errorf("%+v", views[0].NIC)
	}
}
