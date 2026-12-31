package programs

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/metrics"
)

// machine 照着内核的样子造的 /proc 与 /sys
type machine struct {
	t    *testing.T
	root string
}

func (m machine) write(path, text string) {
	m.t.Helper()
	full := filepath.Join(m.root, path)
	if err := errors.Join(os.MkdirAll(filepath.Dir(full), 0o755), os.WriteFile(full, []byte(text), 0o600)); err != nil {
		m.t.Fatal(err)
	}
}

// host 两个核、内存 1000 KiB 用掉 600
func newMachine(t *testing.T) machine {
	m := machine{t, t.TempDir()}
	m.write("proc/meminfo", "MemTotal:       1048576 kB\nMemFree:  1 kB\nMemAvailable:     524288 kB\n")
	m.write("sys/fs/cgroup/cgroup.controllers", "cpu io memory")
	m.clock(100, 0)
	return m
}

// clock 开机多少秒了，两个核一共忙了多少秒
func (m machine) clock(uptime, busy int) {
	m.write("proc/uptime", fmt.Sprintf("%d.50 1.00\n", uptime))
	m.write("proc/stat", fmt.Sprintf("cpu  %d 0 0 999 777 0 0 0 0 0\ncpu0 0 0 0 0 0 0 0 0 0 0\ncpu1 0 0 0 0 0 0 0 0 0 0\nintr 5\n", busy*ticksPerSecond))
}

// group 一个组：用了多少秒 CPU、占着多少 MiB（另有 7 MiB 是缓存）、写了多少字节
func (m machine) group(path string, cpu float64, memory int, written int, pids ...int) {
	dir := "sys/fs/cgroup/" + path + "/"
	m.write(dir+"cpu.stat", fmt.Sprintf("usage_usec %d\nuser_usec 1\n", int(cpu*1e6)))
	m.write(dir+"memory.current", fmt.Sprintln((memory+7)<<20))
	m.write(dir+"memory.stat", fmt.Sprintf("anon 5\nfile 9\ninactive_file %d\nactive_file %d\nslab_reclaimable %d\nslab_unreclaimable 3\n", 4<<20, 2<<20, 1<<20))
	m.write(dir+"io.stat", fmt.Sprintf("8:0 rbytes=0 wbytes=%d rios=1\n253:0 rbytes=0 wbytes=%d rios=1\n", written, written))
	m.write(dir+"cgroup.procs", strings.Trim(strings.ReplaceAll(fmt.Sprint(pids), " ", "\n"), "[]")+"\n")
}

// process 一个进程：开机多少秒时起来的，用了多少秒 CPU，自己占着多少 MiB
func (m machine) process(pid int, comm string, start int, cpu float64, memory int, args ...string) {
	dir := fmt.Sprintf("proc/%d/", pid)
	m.write(dir+"stat", fmt.Sprintf("%d (%s) S 1 1 1 0 -1 4194304 1 0 0 0 %d 0 0 0 20 0 1 0 %d 1 1\n", pid, comm, int(cpu*ticksPerSecond), start*ticksPerSecond))
	m.write(dir+"cmdline", strings.Join(append([]string{comm}, args...), "\x00")+"\x00")
	pages := memory << 20 / os.Getpagesize()
	m.write(dir+"statm", fmt.Sprintf("9999 %d 33 1 0 1 0\n", pages+33))
}

func (m machine) disks() {
	for number, name := range map[string]string{"8:0": "sda", "253:0": "dm-0", "7:0": "loop0"} {
		m.write("sys/block/"+name+"/size", "1")
		if err := errors.Join(os.MkdirAll(filepath.Join(m.root, "sys/dev/block"), 0o755), os.Symlink("../../block/"+name, filepath.Join(m.root, "sys/dev/block", number))); err != nil {
			m.t.Fatal(err)
		}
	}
	m.write("sys/block/dm-0/slaves/sda/size", "1")
}

func (m machine) open(timers ...string) *Reader {
	m.t.Helper()
	set := map[string]bool{}
	for _, name := range timers {
		set[name] = true
	}
	r, err := Open(filepath.Join(m.root, "proc"), filepath.Join(m.root, "sys"), func() map[string]bool { return set })
	if err != nil {
		m.t.Fatal(err)
	}
	return r
}

var began = time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)

// read 起来之后第几秒读一次，按「哪一样」取：一行写成「种类 名字=数」
func read(t *testing.T, r *Reader, second int) map[string]string {
	t.Helper()
	list, err := r.Read(began.Add(time.Duration(second) * time.Second))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, reading := range list {
		text := fmt.Sprintf("%.3g", reading.Total)
		for _, row := range reading.Rows {
			key := row.Key
			name := strings.Trim(key.Unit+"/"+key.Program, "/") + key.Container
			value := row.Value
			if reading.Metric == metrics.MetricProgramMemory {
				value /= 1 << 20
			}
			text += fmt.Sprintf(" | %s %s=%.3g", row.Kind, name, value)
		}
		out[cmp.Or(reading.Direction, reading.Metric)] = text
	}
	return out
}

func check(t *testing.T, got map[string]string, name, want string) {
	t.Helper()
	if got[name] != want {
		t.Errorf("%s\n有 %s\n要 %s", name, got[name], want)
	}
}

const containerID = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// shop 一台什么都有的机器；step 是第几次读，每一次各用掉一样多
func shop(m machine, step int) {
	n := float64(step)
	m.clock(100+60*step, 60*step)
	m.group("system.slice/nginx.service", 50+6*n, 40, 100_000*step, 11, 12)
	m.process(11, "nginx", 5, 1, 1)
	m.process(12, "nginx", 6, 9*n, 1)
	m.group("system.slice/backup.service", 3*n, 20, 9_000_000*step, 21)
	m.group("system.slice/cron.service", 12*n, 30, 0, 31, 32, 33)
	m.process(31, "cron", 7, 0, 1)
	m.process(32, "sh", 8, 0, 2, "-c", "/opt/report.py --password "+secret)
	m.process(33, "python3", 9, 9*n, 25, "/opt/report.py", "--password", secret)
	m.group("system.slice/docker-"+containerID+".scope", 1.5*n, 64, 0, 41, 42)
	m.group("system.slice/home.mount", 100*n, 500, 0)
	m.group("kubepods.slice", 18*n, 300, 0)
	m.group("kubepods.slice/kubepods-podx.slice/cri-containerd-"+strings.Repeat("a", 64)+".scope", 18*n, 300, 0, 91)
	m.group("user.slice/user-1000.slice/session-3.scope", 9*n, 90, 0, 51, 52)
	m.process(51, "bash", 10, 0, 6)
	m.process(52, "node", 11, 6*n, 70, "--key", secret)
	m.group("user.slice/user-1000.slice/session-4.scope", 0, 9, 0, 53)
	m.process(53, "bash", 12, 0, 5)
	m.group("user.slice/user-1000.slice/user@1000.service/app.slice/sync.service", 2.4*n, 10, 0, 61)
	m.write("sys/fs/cgroup/io.stat", fmt.Sprintf("8:0 rbytes=0 wbytes=%d\n253:0 rbytes=0 wbytes=%d\n", 30_000_000*step, 30_000_000*step))
}

func TestRead_WhoUsesWhat(t *testing.T) {
	m := newMachine(t)
	m.disks()
	shop(m, 0)
	r := m.open("backup.service")
	first := read(t, r, 0)
	if first[metrics.MetricProgramCPU] != "" || first[metrics.DiskWrite] != "" {
		t.Errorf("头一次算不出用了多少：%v", first)
	}
	// 整台用掉 512 MiB。cron 里的 python3 写成脚本名，剩下的留在 cron；两次登录合在一起，说不出是谁的那些没有名字
	check(t, first, metrics.MetricProgramMemory, "5.37e+08 | pods =300 | session node=70 | container "+containerID+"=64 | service nginx.service=40"+
		" | service cron.service/report.py=25 | timer backup.service=20 | session =18 | session bash=11 | service sync.service=10")

	shop(m, 1)
	got := read(t, r, 60)
	// 两个核、60 秒，一共 120 秒：整台忙了 60 秒
	check(t, got, metrics.MetricProgramCPU, "0.5 | pods =0.15 | service cron.service/report.py=0.075 | service nginx.service=0.05 | session node=0.05"+
		" | session =0.025 | timer backup.service=0.025 | service cron.service=0.025 | service sync.service=0.02 | container "+containerID+"=0.0125")
	// dm-0 叠在 sda 上，只算一遍
	check(t, got, metrics.DiskWrite, "3e+07 | timer backup.service=9e+06 | service nginx.service=1e+05")
	check(t, got, metrics.DiskRead, "0")
	if text := fmt.Sprintf("%+v", r); strings.Contains(text, secret) {
		t.Error("命令行里的参数留在内存里了")
	}

	if got = read(t, r, 75); got[metrics.MetricProgramMemory] != "" || got[metrics.DiskWrite] != "" || got[metrics.MetricProgramCPU] == "" {
		t.Errorf("CPU 每次都读，内存与读写一分钟一次：%v", got)
	}
}

// 服务重新起来、跑几秒就没了的、早就在但没有看过的
func TestRead_ComesAndGoes(t *testing.T) {
	m := newMachine(t)
	m.group("system.slice/shop.service", 100, 20, 0, 11)
	m.group("system.slice/again.service", 100, 20, 0)
	r := m.open()
	read(t, r, 0)

	m.clock(115, 15)
	m.group("system.slice/again.service", 1.2, 20, 0) // 重新起来过：从 0 数起
	m.group("system.slice/shop.service", 103, 20, 0, 11, 12, 13)
	m.process(11, "shop", 40, 1, 1)
	m.process(12, "ffmpeg", 105, 1.5, 1) // 这一段里起来的，用的都算
	m.process(13, "helper", 50, 99, 1)   // 早就在了：不知道哪些是这一段里的
	m.group("system.slice/once.service", 6, 20, 0)
	check(t, read(t, r, 15), metrics.MetricProgramCPU, "0.5 | service once.service=0.2 | service shop.service=0.05 | service shop.service/ffmpeg=0.05 | service again.service=0.04")
}

// 进过前几名的留一阵，曲线才不断；一直不进的不送
func TestKeeper(t *testing.T) {
	k, list := keeper{}, func(last float64) []Row {
		out := []Row{{Key: metrics.ProgramKey{Pods: true}, Value: 1}, {Key: metrics.ProgramKey{Unit: "last"}, Value: last}}
		for i := range topPrograms + 2 {
			out = append(out, Row{Key: metrics.ProgramKey{Unit: fmt.Sprintf("app-%d", i)}, Value: float64(100 - i)})
		}
		return out
	}
	has := func(rows []Row, unit string) bool {
		for _, row := range rows {
			if row.Key.Unit == unit {
				return true
			}
		}
		return false
	}
	if rows := k.pick(list(200), 1, began); len(rows) != topPrograms+1 || !rows[0].Key.Pods || !has(rows, "last") || has(rows, "app-7") {
		t.Errorf("%+v", rows)
	}
	if rows := k.pick(list(2), 1, began.Add(keptFor-time.Second)); len(rows) != topPrograms+2 || !has(rows, "last") || has(rows, "app-8") {
		t.Errorf("刚进过前几名的要留着：%+v", rows)
	}
	if rows := k.pick(list(0.5), 1, began.Add(keptFor-time.Second)); has(rows, "last") {
		t.Errorf("几乎不用了的不送：%+v", rows)
	}
	if rows := k.pick(list(2), 1, began.Add(keptFor)); has(rows, "last") || len(k.until) != topPrograms {
		t.Errorf("久了的不留：%+v %v", rows, k.until)
	}
}

// cgroup v1：CPU 与内存各在一棵树上，没有读写；没有按组记 CPU 的服务，各个进程加起来
func TestRead_OldKernel(t *testing.T) {
	m := newMachine(t)
	if err := os.Remove(filepath.Join(m.root, "sys/fs/cgroup/cgroup.controllers")); err != nil {
		t.Fatal(err)
	}
	set := func(step float64) {
		m.clock(100+int(15*step), int(15*step))
		m.write("sys/fs/cgroup/systemd/cgroup.procs", "1\n")
		m.write("sys/fs/cgroup/systemd/system.slice/nginx.service/cgroup.procs", "11\n")
		m.write("sys/fs/cgroup/cpuacct/system.slice/nginx.service/cpuacct.usage", fmt.Sprintf("%d\n", int(3e9*step)))
		m.write("sys/fs/cgroup/memory/system.slice/nginx.service/memory.usage_in_bytes", fmt.Sprintln(50<<20))
		m.write("sys/fs/cgroup/memory/system.slice/nginx.service/memory.stat", fmt.Sprintf("inactive_file 1\ntotal_inactive_file %d\ntotal_active_file %d\n", 10<<20, 10<<20))
		m.write("sys/fs/cgroup/systemd/system.slice/cron.service/cgroup.procs", "21\n22\n")
		m.process(21, "cron", 5, 1, 8)
		m.process(22, "backup.sh", 6, 6*step, 9)
	}
	set(0)
	r := m.open()
	first := read(t, r, 0)
	check(t, first, metrics.MetricProgramMemory, "5.37e+08 | service nginx.service=30 | service cron.service/backup.sh=9 | service cron.service=8")
	set(1)
	got := read(t, r, 60)
	check(t, got, metrics.MetricProgramCPU, "0.125 | service cron.service/backup.sh=0.05 | service nginx.service=0.025")
	if _, any := got[metrics.DiskWrite]; any {
		t.Errorf("没有读写：%v", got)
	}
}

func TestOpen_NoGroups(t *testing.T) {
	if _, err := Open("/proc", t.TempDir(), nil); !errors.Is(err, ErrNoGroups) {
		t.Errorf("err=%v", err)
	}
}
