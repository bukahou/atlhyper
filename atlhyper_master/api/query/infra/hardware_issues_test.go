package infra

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
)

func TestHardwareIssues(t *testing.T) {
	rpm := 0.0
	rows := []model.HardwareRow{
		{NodeName: "node-01",
			CPUTemp:   &model.HardwareTempCell{Value: 51, Avg: new(51.0), Status: model.HardwareGood},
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
