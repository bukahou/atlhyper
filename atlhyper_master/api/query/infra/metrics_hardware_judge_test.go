package infra

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
	"AtlHyper/model/metrics"
)

// steady 一台机器上的这些探头，十分钟平均就是现在的读数（另写了平均的照写的）
func steady(sensors []metrics.TempSensor) *metrics.NodeMetrics {
	nm := &metrics.NodeMetrics{NodeName: "node-1"}
	for _, s := range sensors {
		if s.AvgC == nil {
			s.AvgC = new(s.CurrentC)
		}
		nm.Temperature.Sensors = append(nm.Temperature.Sensors, s)
	}
	return nm
}

func boardNode(name string, board, now float64) metrics.NodeMetrics {
	nm := steady([]metrics.TempSensor{
		{Chip: "platform_coretemp_0", ChipName: "coretemp", Sensor: "temp1", Label: "Package id 0", CurrentC: 70, MaxC: 74, CritC: 80},
		{Chip: "platform_board", ChipName: "board_sensors", Sensor: "temp1", Label: "CPU Temperature", CurrentC: now, AvgC: &board},
	})
	nm.NodeName = name
	return *nm
}

func hardwareOf(t *testing.T, nodes ...metrics.NodeMetrics) *model.HardwareHealthResponse {
	t.Helper()
	peers := probePeersOf(nodes)
	resp := &model.HardwareHealthResponse{}
	for i := range nodes {
		resp.Rows = append(resp.Rows, hardwareRow(&nodes[i], peers))
	}
	resp.Issues, resp.Checks = hardwareIssues(resp.Rows)
	return resp
}

// 没有线的探头：十分钟平均比别的节点上同一种探头高出 15 度才提醒，写出探头名字与 CPU 自带的那个；冲一下不算，格子照旧写现在的读数
func TestHardware_UnlinedProbeComparesPeers(t *testing.T) {
	got := hardwareOf(t, boardNode("node-1", 91, 99), boardNode("node-2", 74, 99), boardNode("node-3", 76, 76))
	if len(got.Issues) != 1 {
		t.Fatalf("%+v", got.Issues)
	}
	is := got.Issues[0]
	if is.NodeName != "node-1" || is.Status != model.HardwareWarn || *is.Value != 91 || *is.AboveOthers != 16 || is.Probe != "CPU Temperature" || is.Device != "board_sensors" || *is.CPUTempC != 70 {
		t.Errorf("%+v", is)
	}
	if c := got.Rows[1].OtherTemp; c.Value != 99 || *c.Avg != 74 || c.Status != model.HardwareGood || c.Max != 0 {
		t.Errorf("冲一下的：%+v", c)
	}
	if near := hardwareOf(t, boardNode("node-1", 89.9, 99), boardNode("node-2", 74, 74), boardNode("node-3", 76, 76)); len(near.Issues) != 0 {
		t.Errorf("高 14.9 度：%+v", near.Issues)
	}
}

// 别的节点不够 2 台有同一种探头、名字不同的、一个部件里没有线的那个：都不判，也不算查过
func TestHardware_UnlinedProbeNotJudged(t *testing.T) {
	two := hardwareOf(t, boardNode("node-1", 99, 99), boardNode("node-2", 60, 60))
	if len(two.Issues) != 0 || two.Rows[0].OtherTemp.Status != model.HardwareUnknown || two.Checks != 2 {
		t.Errorf("只有一台可比：%+v，查了 %d 项", two.Issues, two.Checks)
	}
	other := boardNode("node-3", 60, 60)
	other.Temperature.Sensors[1].Label = "Ambient"
	if got := hardwareOf(t, boardNode("node-1", 99, 99), boardNode("node-2", 60, 60), other); len(got.Issues) != 0 {
		t.Errorf("不是同一种探头：%+v", got.Issues)
	}
	peers := []metrics.NodeMetrics{}
	for _, n := range []string{"node-1", "node-2", "node-3"} {
		nm := steady([]metrics.TempSensor{{Chip: "c", ChipName: "k10temp", Sensor: "temp1", CurrentC: 50, CritC: 90}, {Chip: "c", ChipName: "k10temp", Sensor: "temp2", CurrentC: 50}})
		nm.NodeName = n
		peers = append(peers, *nm)
	}
	peers[0].Temperature.Sensors[1].AvgC = new(88.0)
	if got := hardwareOf(t, peers...); len(got.Issues) != 0 || got.Rows[0].Sensors[1].Status != model.HardwareUnknown {
		t.Errorf("同一个部件有带线的探头：%+v", got.Issues)
	}
}

// 有自己的线的照线判，看的是平均；平均没有（采样太少、旧版 Station）时不判，⛔ 不拿一瞬间的读数顶上
func TestHardware_LinedProbeUsesAverage(t *testing.T) {
	cell := func(now float64, avg *float64) *model.HardwareTempCell {
		nm := metrics.NodeMetrics{NodeName: "node-1", Temperature: metrics.NodeTemperature{Sensors: []metrics.TempSensor{{Chip: "coretemp", ChipName: "coretemp", Sensor: "temp1", CurrentC: now, MaxC: 74, CritC: 80, AvgC: avg}}}}
		row := buildHardwareRow(&nm)
		return row.CPUTemp
	}
	for name, c := range map[string]struct {
		now  float64
		avg  *float64
		want model.HardwareStatus
	}{"冲一下": {95, new(60.0), model.HardwareGood}, "一直热": {70, new(81.0), model.HardwareCrit}, "没有平均": {95, nil, model.HardwareUnknown}} {
		if got := cell(c.now, c.avg); got.Status != c.want || got.Value != c.now {
			t.Errorf("%s：%+v，应为 %s", name, got, c.want)
		}
	}
}

// 外面的机器彼此没有关系，不拿来比：没有线的探头不判
func TestMachineHardware_NeverCompares(t *testing.T) {
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{Machines: []metrics.NodeMetrics{boardNode("vm-1", 99, 99), boardNode("vm-2", 60, 60), boardNode("vm-3", 60, 60)}}}
	if got := machineHardware(snap.OTel.Machines); len(got.Issues) != 0 || got.Checks != 3 {
		t.Errorf("%+v", got)
	}
}
