package mac

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	dto "github.com/prometheus/client_model/go"

	"AtlHyper/model_v3/metrics"
)

// 一台装着 Xcode 的 Mac mini：系统盘、两块映像（iOS 模拟器的运行环境、一个打开着的安装包）、一块外接盘、本地快照、NAS
type fakeMac struct {
	families reading
	layout   func() (Layout, error)
	asked    int
	broken   error
}

const gb = 1e9

func (f *fakeMac) Gather() ([]*dto.MetricFamily, error) { return f.families.families(), f.broken }
func (f *fakeMac) Layout() (Layout, error)              { f.asked++; return f.layout() }
func (f *fakeMac) NICs() map[string]NIC {
	return map[string]NIC{"en0": {Up: true, MTU: 1500, Speed: 1e9}, "en1": {MTU: 1500}, "en5": {MTU: 1500, Speed: 1e7}}
}

func (r reading) counter(name string, value float64, labels ...string) {
	r.gauge(name, 0, labels...)
	family := r[name]
	family.Type = dto.MetricType_COUNTER.Enum()
	m := family.Metric[len(family.Metric)-1]
	m.Gauge, m.Counter = nil, &dto.Counter{Value: &value}
}

func (r reading) mounted(device, mount, fsType string, size, avail, purgeable, readOnly float64) {
	labels := []string{"device", device, "mountpoint", mount, "fstype", fsType}
	r.gauge("node_filesystem_size_bytes", size, labels...)
	r.gauge("node_filesystem_avail_bytes", avail, labels...)
	r.gauge("node_filesystem_purgeable_bytes", purgeable, labels...)
	r.gauge("node_filesystem_readonly", readOnly, labels...)
	r.gauge("node_filesystem_files", 1e6, labels...)
}

func macMini(t *testing.T) *fakeMac {
	t.Helper()
	r := reading{}
	for _, mode := range []string{"user", "system", "nice", "idle"} {
		r.counter("node_cpu_seconds_total", 100, "cpu", "0", "mode", mode)
	}
	for _, name := range []string{"node_load1", "node_load5", "node_load15", "node_boot_time_seconds"} {
		r.gauge(name, 3)
	}
	r.gauge("node_uname_info", 1, "sysname", "Darwin", "machine", "arm64", "nodename", "mini")
	r.gauge("node_os_info", 1, "name", "macOS", "version", "26.6.2", "build_id", "25G80", "pretty_name", "")
	for field, value := range map[string]float64{"total_bytes": 16, "internal_bytes": 9, "purgeable_bytes": 1, "wired_bytes": 2, "compressed_bytes": 1, "free_bytes": 0.5,
		"active_bytes": 5, "inactive_bytes": 5, "swap_total_bytes": 2, "swap_used_bytes": 1.5} {
		r.gauge("node_memory_"+field, value*gb)
	}
	r.counter("node_memory_swapped_in_bytes_total", 77*gb)

	r.mounted("/dev/disk3s1s1", "/", "apfs", 494*gb, 20*gb, 0, 1) // 密封的系统卷
	r.mounted("/dev/disk3s5", "/System/Volumes/Data", "apfs", 494*gb, 20*gb, 120*gb, 0)
	r.mounted("/dev/disk1s2", "/System/Volumes/Other", "apfs", 0.5*gb, 0.01*gb, 0, 0)
	r.mounted("/dev/disk5s1", "/Library/Developer/CoreSimulator/Volumes/iOS_23G80", "apfs", 17*gb, 0, 0, 1)
	r.mounted("/dev/disk6s1", "/Volumes/Some Installer", "hfs", 0.3*gb, 0, 0, 1)
	r.mounted("/dev/disk8s2", "/Volumes/Camera", "exfat", 1000*gb, 400*gb, 0, 0)
	r.mounted("com.apple.TimeMachine.2026-12-30-120000.local@/dev/disk3s5", "/Volumes/Snapshot", "apfs", 494*gb, 20*gb, 0, 1)
	r.mounted("//someone@nas/share", "/Volumes/share", "smbfs", 9000*gb, 1*gb, 0, 0)
	for _, disk := range []string{"disk0", "disk4", "disk6", "disk8"} {
		for _, name := range drives {
			r.counter(name, 5, "device", disk)
		}
		r.counter("node_disk_read_errors_total", 0, "device", disk)
	}
	for _, name := range traffic {
		for nic, value := range map[string]float64{"en0": 1000, "en1": 0, "en5": 10, "utun3": 500, "bridge0": 9, "lo0": 80, "awdl0": 7} {
			r.counter(name, value, "device", nic)
		}
	}
	for sensor, celsius := range map[string]float64{"PMU tdie1": 61, "PMU tdie2": 72.5, "PMU2 tdie7": -9200, "PMU tdie9": 999, "PMU tdev1": 90, "NAND CH0 temp": 41, "gas gauge battery": 30} {
		r.gauge("node_thermal_temperature_celsius", celsius, "sensor", sensor)
	}
	return &fakeMac{families: r, layout: func() (Layout, error) {
		physical, err := os.ReadFile("testdata/physical.json")
		all, err2 := os.ReadFile("testdata/all.json")
		if err := errors.Join(err, err2); err != nil {
			return Layout{}, err
		}
		return parseLayout(physical, all)
	}}
}

// said 换好之后有哪几条，写成「指标{标签} 值」
func said(t *testing.T, g *gatherer) []string {
	t.Helper()
	families, _ := g.Gather()
	var out []string
	for _, family := range families {
		for _, m := range family.Metric {
			var labels []string
			for _, l := range m.Label {
				labels = append(labels, l.GetName()+"="+l.GetValue())
			}
			slices.Sort(labels)
			value := m.GetGauge().GetValue()
			if m.Counter != nil {
				value = m.Counter.GetValue()
			}
			if m.Counter != nil != (family.GetType() == dto.MetricType_COUNTER) {
				t.Errorf("%s 的类型与值对不上", family.GetName())
			}
			out = append(out, fmt.Sprintf("%s{%s} %g", family.GetName(), strings.Join(labels, ","), value))
		}
	}
	slices.Sort(out)
	return out
}

func about(lines []string, prefixes ...string) string {
	return strings.Join(slices.DeleteFunc(slices.Clone(lines), func(line string) bool {
		return !slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(line, p) })
	}), "\n")
}

func same(t *testing.T, got, want string) {
	t.Helper()
	if want = strings.TrimSpace(want); got != want {
		t.Errorf("得到\n%s\n要的是\n%s", got, want)
	}
}

func TestAsLinux_Memory(t *testing.T) {
	f := macMini(t)
	same(t, about(said(t, newGatherer(f, f)), "node_memory", "node_vmstat"), `
node_memory_Cached_bytes{} 4.5e+09
node_memory_MemAvailable_bytes{} 5e+09
node_memory_MemFree_bytes{} 5e+08
node_memory_MemTotal_bytes{} 1.6e+10
node_memory_SwapFree_bytes{} 5e+08
node_memory_SwapTotal_bytes{} 2e+09`)
}

// 一块空间一行，写在真的盘上；随时能清掉的算可用；映像、快照、网络盘都不算
func TestAsLinux_Disks(t *testing.T) {
	f := macMini(t)
	same(t, about(said(t, newGatherer(f, f)), "node_filesystem", "node_disk_read_bytes", "node_disk_read_errors"), `
node_disk_read_bytes_total{device=disk0} 5
node_disk_read_bytes_total{device=disk8} 5
node_filesystem_avail_bytes{device=/dev/disk0,fstype=apfs,mountpoint=/} 1.2e+11
node_filesystem_avail_bytes{device=/dev/disk8,fstype=exfat,mountpoint=/Volumes/Camera} 4e+11
node_filesystem_readonly{device=/dev/disk0,fstype=apfs,mountpoint=/} 0
node_filesystem_readonly{device=/dev/disk8,fstype=exfat,mountpoint=/Volumes/Camera} 0
node_filesystem_size_bytes{device=/dev/disk0,fstype=apfs,mountpoint=/} 4.94e+11
node_filesystem_size_bytes{device=/dev/disk8,fstype=exfat,mountpoint=/Volumes/Camera} 1e+12`)
}

func TestSpaces(t *testing.T) {
	layout := Layout{Physical: map[string]bool{"disk0": true, "disk7": true}, Stores: map[string]string{"disk3": "disk0", "disk9": "disk7", "disk5": "disk4"}}
	data := volume{disk: "disk3", mount: dataMount, fsType: apfs, size: 100, avail: 10}
	root := volume{disk: "disk3", mount: "/", fsType: apfs, size: 100, avail: 10, readOnly: true}
	broken := data
	broken.readOnly = true
	for name, c := range map[string]struct {
		in   []volume
		want []volume
	}{
		"系统卷只能读是本来的样子": {[]volume{root, data}, []volume{{"disk0", "/", apfs, 100, 10, false}}},
		"放数据的卷写不进去了要说": {[]volume{root, broken}, []volume{{"disk0", "/", apfs, 100, 10, true}}},
		"外接盘上的两个卷共用一块": {[]volume{{"disk9", "/Volumes/B", apfs, 50, 9, false}, {"disk9", "/Volumes/A", apfs, 50, 9, false}}, []volume{{"disk7", "/Volumes/A", apfs, 50, 9, false}}},
		"两个分区各是一块":     {[]volume{{"disk7", "/Volumes/B", "exfat", 50, 9, false}, {"disk7", "/Volumes/A", "exfat", 40, 8, false}}, []volume{{"disk7", "/Volumes/A", "exfat", 40, 8, false}, {"disk7", "/Volumes/B", "exfat", 50, 9, false}}},
		"能写的映像也不算":     {[]volume{{"disk5", "/Volumes/Image", apfs, 5, 0, false}}, nil},
		"只能读的外接盘不会满":   {[]volume{{"disk7", "/Volumes/Installer", "hfs", 5, 0, true}}, nil},
		"只有系统自己挂的":     {[]volume{{"disk9", "/System/Volumes/Other", apfs, 5, 0, false}}, nil},
	} {
		if got := spaces(c.in, layout); !slices.Equal(got, c.want) {
			t.Errorf("%s：得到 %+v，要的是 %+v", name, got, c.want)
		}
	}
}

// 没有多、没有少就不再问；没有问到时先只看系统盘，隔一会儿再问
func TestDiskBook_AsksOnlyWhenDisksChange(t *testing.T) {
	f := macMini(t)
	g := newGatherer(f, f)
	said(t, g)
	said(t, g)
	if f.asked != 1 {
		t.Fatalf("盘没有变，问了 %d 次", f.asked)
	}
	f.families.counter("node_disk_read_bytes_total", 5, "device", "disk11")
	said(t, g)
	if f.asked != 2 {
		t.Fatalf("多了一块盘，一共问了 %d 次", f.asked)
	}

	f = macMini(t)
	works := f.layout
	f.layout = func() (Layout, error) { return Layout{}, errors.New("没有回答") }
	g = newGatherer(f, f)
	for range 2 {
		same(t, about(said(t, g), "node_filesystem_avail", "node_disk_read_bytes"), `
node_disk_read_bytes_total{device=disk0} 5
node_filesystem_avail_bytes{device=/dev/disk3,fstype=apfs,mountpoint=/} 1.2e+11`)
	}
	if f.asked != 1 {
		t.Fatalf("没有问到之后马上又问了，一共 %d 次", f.asked)
	}
	f.layout = works
	g.disks.failed = time.Now().Add(-askAgain)
	if got := about(said(t, g), "node_filesystem_avail"); !strings.Contains(got, "/Volumes/Camera") {
		t.Errorf("隔一会儿没有再问：%s", got)
	}
}

func TestParseLayout_Unreadable(t *testing.T) {
	for _, text := range []string{"", "{}", `{"WholeDisks":[]}`, "<plist>"} {
		if _, err := parseLayout([]byte(text), []byte("{}")); err == nil {
			t.Errorf("%q 也读懂了", text)
		}
	}
}

func TestAsLinux_Network(t *testing.T) {
	f := macMini(t)
	same(t, about(said(t, newGatherer(f, f)), "node_network_receive_bytes", "node_network_up", "node_network_speed", "node_network_mtu"), `
node_network_mtu_bytes{device=en0} 1500
node_network_mtu_bytes{device=en5} 1500
node_network_receive_bytes_total{device=en0} 1000
node_network_receive_bytes_total{device=en5} 10
node_network_speed_bytes{device=en0} 1.25e+08
node_network_speed_bytes{device=en5} 1.25e+06
node_network_up{device=en0} 1
node_network_up{device=en5} 0`)
}

func TestSpeedIn(t *testing.T) {
	message := make([]byte, 160)
	binary.LittleEndian.PutUint32(message[40:], 1500) // ifi_mtu
	binary.LittleEndian.PutUint64(message[48:], 1e9)  // ifi_baudrate
	if got := speedIn(message); got != 1e9 {
		t.Errorf("速率 %d", got)
	}
	if got := speedIn(message[:50]); got != 0 {
		t.Errorf("读不全时 %d", got)
	}
	binary.LittleEndian.PutUint64(message[48:], 1<<32-1) // 说不出多快的驱动写成这个数
	if got := speedIn(message); got != 0 {
		t.Errorf("说不出多快的，说成了 %d", got)
	}
}

func TestAsLinux_TemperatureAndSystem(t *testing.T) {
	f := macMini(t)
	same(t, about(said(t, newGatherer(f, f)), "node_hwmon", "node_thermal", "node_os"), `
node_hwmon_chip_names{chip=cpu_thermal,chip_name=cpu_thermal} 1
node_hwmon_chip_names{chip=nvme,chip_name=nvme} 1
node_hwmon_temp_celsius{chip=cpu_thermal,sensor=temp1} 72.5
node_hwmon_temp_celsius{chip=nvme,sensor=temp1} 41
node_os_info{build_id=25G80,id=macos,name=macOS,pretty_name=macOS 26.6.2,version_id=26.6.2} 1`)
	for chip, want := range map[string]metrics.TempSensorClass{"cpu_thermal": metrics.TempClassCPU, "nvme": metrics.TempClassDisk} {
		if got := (metrics.TempSensor{Chip: chip, ChipName: chip}).Class(); got != want {
			t.Errorf("%s 当成了 %s", chip, got)
		}
	}
}

// 换出来的每一个名字都是 Station 认的那一套里的；M1 的传感器名字不一样
func TestAsLinux_OnlyNamesWeQuery(t *testing.T) {
	f := macMini(t)
	f.families["node_thermal_temperature_celsius"] = nil
	delete(f.families, "node_thermal_temperature_celsius")
	f.families.gauge("node_thermal_temperature_celsius", 55, "sensor", "pACC MTR Temp Sensor2")
	f.broken = errors.New("有一项没有读成")
	g := newGatherer(f, f)
	families, err := g.Gather()
	if err == nil {
		t.Error("有一项没有读成，没有说")
	}
	wanted := metrics.MachineHardwareMetrics()
	for _, family := range families {
		if !slices.Contains(wanted, family.GetName()) {
			t.Errorf("%s 没有人查", family.GetName())
		}
	}
	if got := about(said(t, g), "node_hwmon_temp"); got != "node_hwmon_temp_celsius{chip=cpu_thermal,sensor=temp1} 55" {
		t.Errorf("M1 的温度：%s", got)
	}
}

func TestModelText(t *testing.T) {
	for _, c := range [][4]string{
		{"Mac mini", "Mac16,10", "Apple M4", "Mac mini (Mac16,10), Apple M4"},
		{"", "Mac16,10", "Apple M4", "Mac16,10, Apple M4"},
		{"Mac mini", "", "", "Mac mini"},
		{"", "", "", ""},
	} {
		if got := modelText(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("%q", got)
		}
	}
}
