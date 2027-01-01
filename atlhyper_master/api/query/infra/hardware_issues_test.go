package infra

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
)

// 温度偏高的写比别的节点高多少（同一种部件，别的节点里中间那个）；不高、或没有别的节点可比时不写
func TestHardwareIssues_AboveOthers(t *testing.T) {
	temp := func(name string, v float64, st model.HardwareStatus) model.HardwareRow {
		return model.HardwareRow{NodeName: name, CPUTemp: &model.HardwareTempCell{Value: v, Status: st}}
	}
	issues, _ := hardwareIssues([]model.HardwareRow{temp("node-01", 50, model.HardwareGood), temp("node-02", 78.5, model.HardwareWarn), temp("node-03", 54, model.HardwareGood), temp("node-04", 61, model.HardwareGood)})
	if len(issues) != 1 || issues[0].AboveOthers == nil || *issues[0].AboveOthers != 24.5 {
		t.Errorf("%+v", issues)
	}
	issues, _ = hardwareIssues([]model.HardwareRow{temp("node-01", 95, model.HardwareGood), temp("node-02", 78, model.HardwareWarn)})
	if issues[0].AboveOthers != nil {
		t.Errorf("比别的低：%v", *issues[0].AboveOthers)
	}
	issues, _ = hardwareIssues([]model.HardwareRow{temp("node-02", 78, model.HardwareWarn)})
	if issues[0].AboveOthers != nil {
		t.Errorf("只有一台：%v", *issues[0].AboveOthers)
	}
}

func TestHardwareIssues(t *testing.T) {
	rpm := 0.0
	rows := []model.HardwareRow{
		{NodeName: "node-01",
			CPUTemp:   &model.HardwareTempCell{Value: 51, Status: model.HardwareGood},
			DiskAwait: &model.HardwareAwaitCell{ValueMs: 6, Device: "sda", Status: model.HardwareGood}},
		{NodeName: "node-03",
			DiskAwait: &model.HardwareAwaitCell{ValueMs: 48.04, Device: "sdb", Status: model.HardwareWarn},
			Undervolt: &model.HardwareUndervoltCell{Status: model.HardwareGood}},
		{NodeName: "node-06",
			Fan:     &model.HardwareFanCell{RPM: &rpm, Status: model.HardwareCrit},
			CPUFreq: &model.HardwareFreqCell{RatioPct: 60, Status: model.HardwareWarn}},
	}
	issues, checks := hardwareIssues(rows)
	if checks != 6 {
		t.Errorf("判定了 6 项：%d", checks)
	}
	if len(issues) != 3 {
		t.Fatalf("%+v", issues)
	}
	if issues[0].NodeName != "node-06" || issues[0].Part != model.HardwarePartFan || issues[0].Unit != "rpm" {
		t.Errorf("crit 在前：%+v", issues[0])
	}
	if d := issues[1]; d.NodeName != "node-03" || d.Part != model.HardwarePartDiskAwait || *d.Value != 48 || d.Unit != "ms" || d.Device != "sdb" {
		t.Errorf("磁盘延迟：%+v", d)
	}
	if f := issues[2]; f.Part != model.HardwarePartCPUFreq || f.Unit != "percent" {
		t.Errorf("降频：%+v", f)
	}
	if empty, n := hardwareIssues(nil); empty == nil || len(empty) != 0 || n != 0 {
		t.Errorf("没有节点时是空数组")
	}
}
