package nodemetrics

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"go.opentelemetry.io/collector/pdata/pmetric"

	"AtlHyper/atlhyper_agent/nodemetrics/readset"
	"AtlHyper/common/logger"
)

// macNode 与装起来时一样地读这台 Mac：官方库 → 换成 Linux 的名字 → 只留送得出去的几个
func macNode(t *testing.T) *node {
	t.Helper()
	c := defaultConfig().(*Config)
	c.Job, c.Read, c.Runs, c.Paths = "node-exporter", readset.Machine, "/nonexistent/*", Paths{Proc: "/proc", Sys: "/sys", Root: "/"}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	n := &node{config: c, writer: c.writer("test"), log: logger.Module("NodeMetrics").Slog()}
	if err := n.start(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	return n
}

// readings 指标名{标签} → 值
func readings(t *testing.T, n *node) map[string]float64 {
	t.Helper()
	read, err := n.scrape(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for _, metric := range read.ResourceMetrics().At(0).ScopeMetrics().At(0).Metrics().All() {
		points := metric.Gauge().DataPoints
		if metric.Type() == pmetric.MetricTypeSum {
			points = metric.Sum().DataPoints
		}
		for _, p := range points().All() {
			var labels []string
			for k, v := range p.Attributes().All() {
				labels = append(labels, k+"="+v.Str())
			}
			out[metric.Name()+"{"+strings.Join(labels, ",")+"}"] = p.DoubleValue()
		}
	}
	return out
}

func command(t *testing.T, line string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "/bin/sh", "-c", line).Output()
	if err != nil {
		t.Fatalf("%s：%v", line, err)
	}
	return strings.TrimSpace(string(out))
}

func number(t *testing.T, text string) float64 {
	t.Helper()
	v, err := strconv.ParseFloat(strings.TrimSuffix(text, "."), 64)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// pages vm_stat 的一行，换成字节
func pages(t *testing.T, said, line string) float64 {
	t.Helper()
	size := regexp.MustCompile(`page size of (\d+) bytes`).FindStringSubmatch(said)
	count := regexp.MustCompile(regexp.QuoteMeta(line) + `: +(\d+)`).FindStringSubmatch(said)
	if size == nil || count == nil {
		t.Fatalf("vm_stat 里没有 %q：\n%s", line, said)
	}
	return number(t, size[1]) * number(t, count[1])
}

// nicBytes netstat 说各网卡收了、发了多少字节
func nicBytes(t *testing.T) map[string][2]float64 {
	t.Helper()
	out := map[string][2]float64{}
	for line := range strings.Lines(command(t, "netstat -ibn")) {
		if f := strings.Fields(line); len(f) == 11 && strings.HasPrefix(f[2], "<Link#") {
			out[strings.TrimSuffix(f[0], "*")] = [2]float64{number(t, f[6]), number(t, f[9])}
		}
	}
	return out
}

// diskBytes iostat 说一块盘从开机起一共读写了多少字节
func diskBytes(t *testing.T, disk string) float64 {
	t.Helper()
	lines := strings.Split(command(t, "iostat -Id "+disk), "\n")
	f := strings.Fields(lines[len(lines)-1])
	return number(t, f[len(f)-1]) * (1 << 20)
}

// 读出来的与系统自带的命令说的对得上，名字都是 Linux 的那一套
func TestMac_SameAsSystemCommands(t *testing.T) {
	n := macNode(t)
	readings(t, n)
	nicsBefore, diskBefore := nicBytes(t), diskBytes(t, "disk0")
	got := readings(t, n)
	vm, load := command(t, "vm_stat"), strings.Fields(command(t, "sysctl -n vm.loadavg")) // { 1.23 1.45 1.67 }
	nicsAfter, diskAfter := nicBytes(t), diskBytes(t, "disk0")

	t.Logf("%-52s %22s   %s", "这里读到的", "", "系统自带的命令说的")
	between := func(name string, low, high float64, from string) {
		t.Helper()
		value, ok := got[name]
		t.Logf("%-52s %22.2f   %.2f – %.2f（%s）", name, value, low, high, from)
		if !ok || value < low || value > high {
			t.Errorf("%s = %f（有没有：%t），%s 说在 %f 到 %f 之间", name, value, ok, from, low, high)
		}
	}
	near := func(name string, want, tolerance float64, from string) {
		t.Helper()
		between(name, want-tolerance, want+tolerance, from)
	}

	total := number(t, command(t, "sysctl -n hw.memsize"))
	near("node_memory_MemTotal_bytes{}", total, 0, "sysctl hw.memsize")
	used := pages(t, vm, "Anonymous pages") - pages(t, vm, "Pages purgeable") + pages(t, vm, "Pages wired down") + pages(t, vm, "Pages occupied by compressor")
	near("node_memory_MemAvailable_bytes{}", total-used, total/20, "vm_stat")
	swap := regexp.MustCompile(`total = ([0-9.]+)M`).FindStringSubmatch(command(t, "sysctl -n vm.swapusage"))
	near("node_memory_SwapTotal_bytes{}", number(t, swap[1])*(1<<20), 1<<30, "sysctl vm.swapusage")

	root := "{device=/dev/disk0,fstype=apfs,mountpoint=/}"
	df := strings.Fields(command(t, "df -k /System/Volumes/Data | tail -1"))
	size, free := number(t, df[1])*1024, number(t, df[3])*1024
	near("node_filesystem_size_bytes"+root, size, 0, "df 的总量")
	near("node_filesystem_size_bytes"+root, number(t, command(t, "diskutil info -plist / | plutil -extract APFSContainerSize raw -")), 0, "diskutil 的容器大小")
	between("node_filesystem_avail_bytes"+root, free-(1<<30), size, "df 的可用（另加随时能清掉的）")
	near("node_filesystem_readonly"+root, 0, 0, "系统写得进去")
	reads, writes := got["node_disk_read_bytes_total{device=disk0}"], got["node_disk_written_bytes_total{device=disk0}"]
	got["读 + 写 {device=disk0}"] = reads + writes
	between("读 + 写 {device=disk0}", diskBefore-(1<<20), diskAfter+(1<<20), "iostat -Id disk0")

	seen := 0
	for name, before := range nicsBefore {
		after := nicsAfter[name]
		if _, sent := got["node_network_receive_bytes_total{device="+name+"}"]; !sent {
			continue
		}
		seen++
		between("node_network_receive_bytes_total{device="+name+"}", before[0], after[0], "netstat -ibn")
		between("node_network_transmit_bytes_total{device="+name+"}", before[1], after[1], "netstat -ibn")
	}
	if seen == 0 {
		t.Errorf("一块网卡都没有对上：%v", nicsBefore)
	}

	for i, name := range []string{"node_load1{}", "node_load5{}", "node_load15{}"} {
		near(name, number(t, load[i+1]), 0.5, "sysctl vm.loadavg")
	}
	boot := regexp.MustCompile(`sec = (\d+)`).FindStringSubmatch(command(t, "sysctl -n kern.boottime"))
	near("node_boot_time_seconds{}", number(t, boot[1]), 1, "sysctl kern.boottime")
	cores, seconds := map[string]bool{}, 0.0
	for name, value := range got {
		if strings.HasPrefix(name, "node_cpu_seconds_total{") {
			cores[name[:strings.Index(name, ",mode=")]] = true
			seconds += value
		}
	}
	got["有几个核"], got["各核加起来的秒数"] = float64(len(cores)), seconds
	near("有几个核", number(t, command(t, "sysctl -n hw.logicalcpu")), 0, "sysctl hw.logicalcpu")
	up := time.Since(time.Unix(int64(number(t, boot[1])), 0)).Seconds() * float64(len(cores))
	between("各核加起来的秒数", up*0.9, up*1.02, "开机多久 × 核数")
	version := "version_id=" + command(t, "sw_vers -productVersion")
	if !slices.ContainsFunc(keys(got), func(name string) bool {
		return strings.HasPrefix(name, "node_os_info{") && strings.Contains(name, version) && strings.Contains(name, "pretty_name=macOS")
	}) {
		t.Errorf("系统的版本不是 %s", version)
	}
	for _, name := range keys(got) {
		t.Logf("全部：%s %g", name, got[name])
	}
}

func keys(m map[string]float64) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// 打开一个塞满了的磁盘映像（iOS 模拟器的运行环境、安装包都是这样的）：多了一个 diskN，但不是多了一块快满的盘
func TestMac_DiskImageIsNotADisk(t *testing.T) {
	n := macNode(t)
	before := mounts(readings(t, n))
	dir := t.TempDir()
	image := filepath.Join(dir, "image.dmg")
	command(t, "hdiutil create -quiet -size 30m -fs APFS -volname AtlHyperTest "+image)
	at := filepath.Join(dir, "mounted")
	command(t, "hdiutil attach -quiet -nobrowse -mountpoint "+at+" "+image)
	defer func() { _ = exec.Command("hdiutil", "detach", "-quiet", "-force", at).Run() }()
	_ = os.WriteFile(filepath.Join(at, "full"), make([]byte, 40<<20), 0o644) // 写到满为止
	if now := command(t, "mount"); !strings.Contains(now, at) {
		t.Fatalf("没有挂上，等于没有试：\n%s", now)
	}
	if after := mounts(readings(t, n)); !slices.Equal(before, after) || len(before) == 0 {
		t.Errorf("挂上映像之前 %q，之后 %q\n%s", before, after, command(t, "mount; diskutil list"))
	}
	t.Logf("算作盘的：%q；挂着的：\n%s", before, command(t, "mount; diskutil list"))
}

func mounts(got map[string]float64) (out []string) {
	for _, name := range keys(got) {
		if strings.HasPrefix(name, "node_filesystem_size_bytes{") {
			out = append(out, fmt.Sprintf("%s %g", name, got[name]))
		}
	}
	return out
}

// 读一次要多久、用多少处理器：装着的程序十五秒读一次
func TestMac_CostOfReading(t *testing.T) {
	n := macNode(t)
	began := time.Now()
	readings(t, n)
	t.Logf("头一次（要问盘是怎么摆的）%s", time.Since(began))
	const times = 20
	used := func(who int) time.Duration {
		var usage syscall.Rusage
		if err := syscall.Getrusage(who, &usage); err != nil {
			t.Fatal(err)
		}
		return time.Duration(usage.Utime.Nano() + usage.Stime.Nano())
	}
	began, own, others := time.Now(), used(syscall.RUSAGE_SELF), used(syscall.RUSAGE_CHILDREN)
	for range times {
		readings(t, n)
	}
	each, cpu := time.Since(began)/times, (used(syscall.RUSAGE_SELF)-own)/times
	t.Logf("之后每次 %s，处理器 %s，另起的程序 %s", each, cpu, used(syscall.RUSAGE_CHILDREN)-others)
	if each > time.Second || used(syscall.RUSAGE_CHILDREN) != others {
		t.Error("平时读一次太久，或还在另起别的程序")
	}
}
