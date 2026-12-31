package programs

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"AtlHyper/model_v3/metrics"
)

// MacList 列一遍 Mac 上的进程，照它的输出认（-c：只给程序文件的名字，不给命令行）
var MacList = []string{"/bin/ps", "-Aceo", "pid,time,rss,comm"}

// MacWhole 整台 Mac，由读这台机器的指标的那一半给
type MacWhole struct {
	Busy   float64 // 各个核一共忙了多少秒，开机以来
	Cores  int
	Memory float64 // 用着多少字节
}

// MacReader Mac 上没有 cgroup：一个进程一个进程看，同名的合起来。读写没有，ps 不给
type MacReader struct {
	list  func() ([]byte, error)
	whole func() (MacWhole, bool)

	at     time.Time
	spent  map[macProcess]float64 // 各进程上一次一共用了多少秒
	busy   float64
	restAt time.Time
	keep   [2]keeper // CPU、内存
}

type macProcess struct {
	pid  int
	name string
}

type macUsage struct {
	macProcess
	spent  float64 // 秒
	memory float64 // 字节
}

// OpenMac list 列一遍进程；whole 整台的，还没有读到过时说没有
func OpenMac(list func() ([]byte, error), whole func() (MacWhole, bool)) *MacReader {
	return &MacReader{list: list, whole: whole}
}

// Read 与 Reader.Read 一样
func (r *MacReader) Read(at time.Time) ([]Reading, error) {
	whole, known := r.whole()
	if !known {
		return nil, nil
	}
	listed, err := r.list()
	if err != nil {
		return nil, err
	}
	processes := macProcesses(string(listed))
	if len(processes) == 0 {
		return nil, errors.New("ps 列出来的一行都认不出")
	}
	out := r.cpu(processes, whole, at)
	if r.restAt.IsZero() || at.Sub(r.restAt) > metrics.ProgramRestEvery-metrics.ProgramCPUEvery/2 {
		r.restAt = at
		all := rows{}
		for _, p := range processes {
			all.add(metrics.ProgramKey{Program: p.name}, metrics.ProgramPlain, p.memory)
		}
		out = append(out, macReading(metrics.MetricProgramMemory, time.Time{}, whole.Memory, r.keep[1].pick(all.list(), leastMemory, at)))
	}
	return out, nil
}

func (r *MacReader) cpu(processes []macUsage, whole MacWhole, at time.Time) []Reading {
	since, before, busy := r.at, r.spent, r.busy
	r.at, r.spent, r.busy = at, map[macProcess]float64{}, whole.Busy
	all := rows{}
	for _, p := range processes {
		r.spent[p.macProcess] = p.spent // 上一次没有的是之后才起来的，用的全是这一段里的
		all.add(metrics.ProgramKey{Program: p.name}, metrics.ProgramPlain, p.spent-min(before[p.macProcess], p.spent))
	}
	capacity := at.Sub(since).Seconds() * float64(whole.Cores)
	if before == nil || capacity <= 0 {
		return nil
	}
	list := all.list()
	for i := range list {
		list[i].Value = min(1, list[i].Value/capacity)
	}
	return []Reading{macReading(metrics.MetricProgramCPU, since, min(1, (whole.Busy-min(busy, whole.Busy))/capacity), r.keep[0].pick(list, leastCPU/float64(whole.Cores), at))}
}

// macReading 整台的不比列出来的加起来少：几个进程共用的内存，ps 在每一个上都算；整台的 CPU 也不是同一刻读的
func macReading(metric string, since time.Time, total float64, rows []Row) Reading {
	sum := 0.0
	for _, row := range rows {
		sum += row.Value
	}
	return Reading{Metric: metric, Since: since, Total: max(total, sum), Rows: rows}
}

// macProcesses 一行是编号、用过多少 CPU、占多少内存（KiB）、程序名；名字里可以有空格，表头与认不出的跳过
func macProcesses(listed string) []macUsage {
	var out []macUsage
	for line := range strings.Lines(listed) {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		spent, err2 := macSeconds(fields[1])
		memory, err3 := strconv.ParseFloat(fields[2], 64)
		name := strings.Join(fields[3:], " ")
		if errors.Join(err1, err2, err3) != nil || !metrics.ValidPlainProgramName(name) {
			continue
		}
		out = append(out, macUsage{macProcess{pid, name}, spent, memory * 1024})
	}
	return slices.Clip(out)
}

// macSeconds 「分:秒」「时:分:秒」，前面可以有「天-」
func macSeconds(text string) (float64, error) {
	days, rest, ok := strings.Cut(text, "-")
	if !ok {
		days, rest = "0", text
	}
	total, err := strconv.ParseFloat(days, 64)
	if err != nil {
		return 0, err
	}
	total *= 24 * 3600
	parts := strings.Split(rest, ":")
	for i, part := range parts {
		n, err := strconv.ParseFloat(part, 64)
		if err != nil {
			return 0, err
		}
		total += n * math.Pow(60, float64(len(parts)-1-i))
	}
	return total, nil
}
