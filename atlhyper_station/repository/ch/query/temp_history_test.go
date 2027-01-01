package query

import (
	"testing"
	"time"
)

// 温度曲线与节点表、快照里的 CPU 温度同一个口径：只看 CPU 类传感器（按 chip 的可读名或路径分类），每格取最热的一个（各 chip 先按格平均）；
// 主板、网卡、硬盘等其他传感器再热也不算进来
func TestCPUTempPoints_OnlyCPUClassSensors(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	t1 := t0.Add(5 * time.Minute)
	rows := []tempRow{
		{ts: t0, chip: "platform_coretemp_0", value: 51.04},
		{ts: t0, chip: "wmi_bus_pnp0c14:02", value: 73}, // 主板（其他）
		{ts: t0, chip: "nvme_nvme0", value: 57.85},      // 硬盘
		{ts: t1, chip: "platform_coretemp_0", value: 50},
		{ts: t1, chip: "pci0000:00_0000:00:18_3", value: 54.63}, // k10temp（靠可读名认出）
		{ts: t1, chip: "wmi_bus_pnp0c14:02", value: 74},
	}
	names := map[string]string{"pci0000:00_0000:00:18_3": "k10temp", "wmi_bus_pnp0c14:02": "hp_wmi_sensors", "nvme_nvme0": "nvme"}
	got, _ := cpuTempSeries(rows, names)
	if len(got) != 2 || got[0].Value != 51 || got[1].Value != 54.6 || !got[0].Timestamp.Equal(t0) {
		t.Errorf("每格取 CPU 类里最热的（保留一位小数）：%+v", got)
	}
	if got, _ := cpuTempSeries([]tempRow{{ts: t0, chip: "nvme_nvme0", value: 40}}, names); len(got) != 0 {
		t.Errorf("没有 CPU 类传感器：没有点（不拿别的传感器充当 CPU 温度）：%+v", got)
	}
}

// 每格的平均画成线，另给每格里的最高值（短时冲高不被平均抹平）：两条都只看 CPU 类传感器，各自取最热的一个
func TestCPUTempPoints_AverageAndPeak(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	rows := []tempRow{
		{ts: t0, chip: "platform_coretemp_0", value: 51.04, peak: 78.2},
		{ts: t0, chip: "platform_coretemp_1", value: 49, peak: 81},
		{ts: t0, chip: "nvme_nvme0", value: 57.85, peak: 90}, // 硬盘：不算
	}
	avg, peak := cpuTempSeries(rows, map[string]string{"nvme_nvme0": "nvme"})
	if len(avg) != 1 || avg[0].Value != 51 || len(peak) != 1 || peak[0].Value != 81 {
		t.Errorf("平均取最热的 CPU 传感器的平均，最高取 CPU 传感器里的最高：%+v %+v", avg, peak)
	}
}
