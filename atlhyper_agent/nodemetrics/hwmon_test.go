//go:build linux

package nodemetrics

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/alecthomas/kingpin/v2"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/node_exporter/collector"

	"AtlHyper/common/logger"
)

// fakeChips 造一个 /sys：目录 → 它在哪个设备下面、name 文件写什么、温度多少（千分之一度）
func fakeChips(t *testing.T, chips map[string][3]string) (sys string) {
	t.Helper()
	sys = t.TempDir()
	must := func(err error) {
		if err != nil {
			t.Helper()
			t.Fatal(err)
		}
	}
	for dir, chip := range chips {
		at := filepath.Join(sys, "class", "hwmon", dir)
		must(os.MkdirAll(at, 0o755))
		if chip[0] != "" {
			device := filepath.Join(sys, "devices", chip[0])
			must(os.MkdirAll(device, 0o755))
			must(os.Symlink(device, filepath.Join(at, "device")))
		}
		must(os.WriteFile(filepath.Join(at, "name"), []byte(chip[1]+"\n"), 0o644))
		must(os.WriteFile(filepath.Join(at, "temp1_input"), []byte(chip[2]+"\n"), 0o644))
	}
	return sys
}

// only 只读库里的这一项
type only struct{ collector.Collector }

func (only) Describe(chan<- *prometheus.Desc)      {}
func (o only) Collect(ch chan<- prometheus.Metric) { _ = o.Update(ch) }

// readChips 真的让库去读这个 /sys：芯片的名字 → 温度
func readChips(t *testing.T, sys string, original map[string]string) map[string][]float64 {
	t.Helper()
	if _, err := kingpin.CommandLine.Parse((&Config{Paths: Paths{Proc: "/proc", Sys: sys, Root: "/"}}).libraryFlags("linux")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = kingpin.CommandLine.Parse((&Config{Paths: thisMachine}).libraryFlags("linux")) })
	hwmon, err := collector.NewHwMonCollector(logger.Module("test").Slog())
	if err != nil {
		t.Fatal(err)
	}
	registry := prometheus.NewRegistry()
	registry.MustRegister(only{hwmon})
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]float64{}
	for _, family := range families {
		if family.GetName() != "node_hwmon_temp_celsius" {
			continue
		}
		restoreChipNames(family, original)
		for _, m := range family.Metric {
			got[labelValue(m, labelChip)] = append(got[labelValue(m, labelChip)], m.Gauge.GetValue())
		}
	}
	return got
}

// 几个芯片在同一个设备下面：名字与 1.8.2 一样，都用设备的名字；同一个传感器只留第一条。
// 先看库自己给的确实是改过的名字：它哪天又改了写法，这里会红
func TestChipNames_SameAsBefore(t *testing.T) {
	const board = "platform/asus-nb-wmi"
	sys := fakeChips(t, map[string][3]string{
		"hwmon0": {"pci0000:00/0000:00:18.3", "k10temp", "40000"},
		"hwmon1": {board, "asus", "41000"},
		"hwmon2": {board, "asus_wmi_sensors", "42000"},
		"hwmon3": {"i2c-2/2-0050", "spd5118", "43000"}, // 两个名字也一样：库用目录名分开
		"hwmon4": {"i2c-2/2-0050", "spd5118", "44000"},
		"hwmon5": {"", "acpitz", "45000"}, // 没有设备：按 name 文件
	})
	raw := readChips(t, sys, nil)
	want := []string{"acpitz", "i2c_2_2_0050_hwmon3", "i2c_2_2_0050_hwmon4", "pci0000:00_0000:00:18_3", "platform_asus_nb_wmi_asus", "platform_asus_nb_wmi_asus_wmi_sensors"}
	if got := slices.Sorted(maps.Keys(raw)); !slices.Equal(got, want) {
		t.Fatalf("库给的名字 %q，要 %q", got, want)
	}
	got := readChips(t, sys, originalChips(sys))
	if want := map[string][]float64{"acpitz": {45}, "i2c_2_2_0050": {43}, "pci0000:00_0000:00:18_3": {40}, "platform_asus_nb_wmi": {41}}; !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("改回来之后 %v，要 %v", got, want)
	}
}

// 没有重名的一个都不动；别的指标不动
func TestChipNames_UntouchedOtherwise(t *testing.T) {
	sys := fakeChips(t, map[string][3]string{"hwmon0": {"platform/a", "a", "40000"}, "hwmon1": {"platform/b", "b", "41000"}})
	if got := originalChips(sys); len(got) != 0 {
		t.Errorf("没有重名却要改 %v", got)
	}
	if got := originalChips(filepath.Join(sys, "没有这个目录")); len(got) != 0 {
		t.Errorf("没有温度芯片的机器：%v", got)
	}
	name, label, value := "node_network_up", labelChip, "x_a"
	other := &dto.MetricFamily{Name: &name, Metric: []*dto.Metric{{Label: []*dto.LabelPair{{Name: &label, Value: &value}}}}}
	restoreChipNames(other, map[string]string{"x_a": "x"})
	if got := labelValue(other.Metric[0], labelChip); got != "x_a" {
		t.Errorf("别的指标也改了：%s", got)
	}
}
