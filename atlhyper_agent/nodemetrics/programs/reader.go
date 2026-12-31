package programs

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"AtlHyper/model_v3/metrics"
)

// 用得比这还少的不送，算在「其他」里
const (
	leastCPU    = 0.001   // 一个核的千分之一
	leastMemory = 4 << 20 // 字节
	leastDisk   = 1 << 10 // 每秒的字节
)

// ErrNoGroups 这台机器的内核没有按组记账，或看不到（没有挂 /sys/fs/cgroup）
var ErrNoGroups = errors.New("看不到 cgroup，说不出每个程序用了多少")

// Reading 一样东西这一次读到的：送哪几个、整台一共多少
type Reading struct {
	Metric    string
	Direction string    // 只有读写有
	Since     time.Time // 从什么时候起算；内存是当时的，为零
	Total     float64
	Rows      []Row
}

// Reader 隔 metrics.ProgramCPUEvery 读一次，自己记着上一次的
type Reader struct {
	proc   string
	tree   tree
	timers func() map[string]bool // 定时器起的是哪几个服务（带 .service）；没有问到的为空

	names, seen map[processKey]named // 认过名字的；seen 是这一次还在的

	cpuAt     time.Time
	cpuGroups map[string]float64     // 各组上一次一共用了多少微秒
	cpuTicks  map[processKey]float64 // 各进程上一次一共用了多少微秒
	booted    uint64                 // 上一次读时开机多少个滴答了：在它之后起来的进程，用的全是这一段里的
	busy      float64                // 整台机器上一次一共忙了多少微秒

	restAt    time.Time
	disk      map[string][2]float64
	diskTotal [2]float64

	keep [4]keeper // CPU、内存、读、写
}

// Open 从 proc、sys（在容器里是挂进来的目录）读这台机器
func Open(proc, sys string, timers func() map[string]bool) (*Reader, error) {
	t, ok := openTree(sys)
	if !ok {
		return nil, ErrNoGroups
	}
	return &Reader{proc: proc, tree: t, timers: timers, names: map[processKey]named{}}, nil
}

// Read 读一次：CPU 每次都有，内存与读写隔 metrics.ProgramRestEvery 才有。CPU 与读写头一次没有，算不出差
func (r *Reader) Read(at time.Time) ([]Reading, error) {
	r.seen = map[processKey]named{}
	groups, timers := r.tree.list(), r.timers()
	for i := range groups {
		if groups[i].kind == metrics.ProgramService && timers[groups[i].key.Unit] {
			groups[i].kind = metrics.ProgramTimer
		}
	}
	inside := make([][]process, len(groups))
	for i, g := range groups {
		inside[i] = r.inside(g)
	}
	cpu, err := r.cpu(groups, inside, at)
	if err != nil {
		return nil, err
	}
	out := cpu
	if r.restAt.IsZero() || at.Sub(r.restAt) > metrics.ProgramRestEvery-metrics.ProgramCPUEvery/2 {
		if memory, ok := r.memory(groups, inside, at); ok {
			out = append(out, memory)
		}
		out = append(out, r.diskIO(groups, at)...)
		r.restAt = at
	}
	r.names = r.seen
	return out, nil
}

// inside 要按程序分的组里的进程：登录会话，与一个服务里不止一个进程的。内核没有给这一组记账的也要，只能逐个加
func (r *Reader) inside(g group) []process {
	if g.kind == metrics.ProgramPods {
		return nil
	}
	_, counted := r.tree.cpuUsed(g.path)
	if g.kind == metrics.ProgramContainer && counted {
		return nil
	}
	pids := r.tree.pids(g.path)
	if len(pids) < 2 && g.kind != metrics.ProgramSession && counted {
		return nil
	}
	return r.processes(pids)
}

// rows 按「是谁」合好的
type rows map[metrics.ProgramKey]*Row

func (all rows) add(key metrics.ProgramKey, kind metrics.ProgramKind, value float64) {
	if value <= 0 {
		return
	}
	if all[key] == nil {
		all[key] = &Row{Key: key, Kind: kind}
	}
	all[key].Value += value
}

// split 一组用掉的分到里面的程序上。服务的主程序（最早起来的那个）算在服务自己那一行，别的程序各一行；
// 已经退出、看不到了的，也留在服务或会话自己那一行。whole 小于 0 是内核没有给这一组记，各个进程加起来就是
func (all rows) split(g group, inside []process, whole float64, used func(process) float64) {
	main := ""
	if g.kind != metrics.ProgramSession && len(inside) > 0 {
		main = slices.MinFunc(inside, func(a, b process) int {
			if a.start != b.start {
				return int(int64(a.start - b.start))
			}
			return a.pid - b.pid
		}).name
	}
	shared := g.kind == metrics.ProgramSession || g.kind == metrics.ProgramService || g.kind == metrics.ProgramTimer
	sum, others := 0.0, 0.0
	for _, p := range inside {
		value := used(p)
		sum += value
		if shared && p.name != "" && p.name != main {
			others += value
			key := g.key
			key.Program = p.name
			all.add(key, g.kind, value)
		}
	}
	if whole < 0 {
		whole = sum
	}
	all.add(g.key, g.kind, whole-others)
}

func (all rows) list() []Row {
	out := make([]Row, 0, len(all))
	for _, row := range slices.Collect(maps.Values(all)) {
		out = append(out, *row)
	}
	return out
}

func (r *Reader) cpu(groups []group, inside [][]process, at time.Time) ([]Reading, error) {
	busy, cores, err := r.wholeCPU()
	if err != nil {
		return nil, err
	}
	first, lastGroups, lastTicks := r.cpuGroups == nil, r.cpuGroups, r.cpuTicks
	r.cpuGroups, r.cpuTicks = map[string]float64{}, map[processKey]float64{}
	all := rows{}
	for i, g := range groups {
		whole := -1.0
		if used, ok := r.tree.cpuUsed(g.path); ok {
			r.cpuGroups[g.path], whole = used, since(lastGroups[g.path], used)
		}
		all.split(g, inside[i], whole, func(p process) float64 {
			used := float64(p.cpu) * 1e6 / ticksPerSecond
			r.cpuTicks[p.key()] = used
			before, known := lastTicks[p.key()]
			if !known && p.start < r.booted { // 早就在了、上一次没有看它：不知道哪些是这一段里的
				return 0
			}
			return used - min(before, used)
		})
	}
	since, spent := r.cpuAt, busy-min(r.busy, busy)
	r.cpuAt, r.busy, r.booted = at, busy, r.uptime()
	elapsed := at.Sub(since)
	if first || elapsed <= 0 {
		return nil, nil
	}
	capacity := elapsed.Seconds() * 1e6 * float64(cores)
	list := all.list()
	for i := range list {
		list[i].Value = min(1, list[i].Value/capacity)
	}
	return []Reading{{Metric: metrics.MetricProgramCPU, Since: since, Total: min(1, spent/capacity), Rows: r.keep[0].pick(list, leastCPU/float64(cores), at)}}, nil
}

// since 累计值这一段涨了多少；变小了是重新起来过，从 0 算起
func since(before, now float64) float64 {
	if now < before {
		return now
	}
	return now - before
}

// wholeCPU 整台机器开机以来忙了多少微秒、有几个核。等磁盘的不算忙：那时谁都没有在用
func (r *Reader) wholeCPU() (busy float64, cores int, err error) {
	raw, err := os.ReadFile(filepath.Join(r.proc, "stat"))
	if err != nil {
		return 0, 0, err
	}
	for line := range strings.Lines(string(raw)) {
		fields := strings.Fields(line)
		if len(fields) < 9 || !strings.HasPrefix(fields[0], "cpu") {
			break // 各个核都在最前面
		}
		if fields[0] != "cpu" {
			cores++
			continue
		}
		for _, i := range []int{1, 2, 3, 6, 7} { // user nice system irq softirq
			busy += float64(number(fields[i])) * 1e6 / ticksPerSecond
		}
	}
	if cores == 0 {
		return 0, 0, errors.New("/proc/stat 里没有各个核的")
	}
	return busy, cores, nil
}

// uptime 开机多少个滴答了
func (r *Reader) uptime() uint64 {
	raw, _ := os.ReadFile(filepath.Join(r.proc, "uptime"))
	seconds, _, _ := strings.Cut(string(raw), ".")
	return number(seconds) * ticksPerSecond
}

func (r *Reader) memory(groups []group, inside [][]process, at time.Time) (Reading, bool) {
	const kb = 1 << 10
	info := filepath.Join(r.proc, "meminfo")
	total, ok := field(info, "MemTotal:")
	free, also := field(info, "MemAvailable:")
	if !ok || !also {
		return Reading{}, false
	}
	all := rows{}
	for i, g := range groups {
		whole, counted := r.tree.memoryUsed(g.path)
		processes := inside[i]
		if !counted {
			if whole = -1; processes == nil && g.kind != metrics.ProgramPods {
				processes = r.processes(r.tree.pids(g.path))
			}
		}
		all.split(g, processes, whole, r.ownMemory)
	}
	return Reading{Metric: metrics.MetricProgramMemory, Total: (total - min(free, total)) * kb, Rows: r.keep[1].pick(all.list(), leastMemory, at)}, true
}

// diskIO 读与写；这台机器没有按组记的（cgroup v1，或 systemd 没有打开）一样都没有
func (r *Reader) diskIO(groups []group, at time.Time) []Reading {
	last, lastTotal, now := r.disk, r.diskTotal, map[string][2]float64{}
	all, sum := [2]rows{{}, {}}, [2]float64{}
	for _, g := range groups {
		read, written, ok := r.tree.diskUsed(g.path)
		if !ok {
			continue
		}
		now[g.path] = [2]float64{read, written}
		for i, value := range now[g.path] {
			all[i].add(g.key, g.kind, since(last[g.path][i], value))
			sum[i] += value
		}
	}
	if len(now) == 0 {
		return nil
	}
	if read, written, ok := r.tree.diskUsed(""); ok {
		sum = [2]float64{read, written}
	}
	r.disk, r.diskTotal = now, sum
	if last == nil {
		return nil
	}
	out := make([]Reading, 2)
	for i, direction := range []string{metrics.DiskRead, metrics.DiskWrite} {
		out[i] = Reading{Metric: metrics.MetricProgramDiskIO, Direction: direction, Since: r.restAt, Total: since(lastTotal[i], sum[i]),
			Rows: r.keep[2+i].pick(all[i].list(), leastDisk*at.Sub(r.restAt).Seconds(), at)}
	}
	return out
}
