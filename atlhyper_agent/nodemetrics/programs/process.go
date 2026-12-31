package programs

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// process 一个组里的一个进程
type process struct {
	pid   int
	start uint64 // 开机后第几个滴答起来的；进程号会重复用，加上它才认得出是同一个
	cpu   uint64 // 一共用了多少个滴答
	name  string
}

type processKey struct {
	pid   int
	start uint64
}

func (p process) key() processKey { return processKey{p.pid, p.start} }

// named 已经认过名字的；换成了别的程序（exec）时 comm 会变，再认一次
type named struct{ comm, name string }

// ticksPerSecond /proc 里的时间都按它算（USER_HZ），Linux 上固定是 100
const ticksPerSecond = 100

// processes 这几个进程现在怎样；已经退出的不在里面
func (r *Reader) processes(pids []int) []process {
	var out []process
	for _, pid := range pids {
		if p, ok := r.process(pid); ok {
			out = append(out, p)
		}
	}
	return out
}

func (r *Reader) process(pid int) (process, bool) {
	dir := filepath.Join(r.proc, strconv.Itoa(pid))
	line, err := os.ReadFile(filepath.Join(dir, "stat"))
	if err != nil {
		return process{}, false
	}
	// 「pid (程序名) 状态 …」：程序名里可以有空格与括号，认最后一个右括号
	begin, end := bytes.IndexByte(line, '('), bytes.LastIndexByte(line, ')')
	if begin < 0 || end < begin {
		return process{}, false
	}
	fields := strings.Fields(string(line[end+1:]))
	const user, system, started = 11, 12, 19 // 从状态那一格数起
	if len(fields) <= started {
		return process{}, false
	}
	p := process{pid: pid, start: number(fields[started]), cpu: number(fields[user]) + number(fields[system])}
	comm := string(line[begin+1 : end])
	known, ok := r.names[p.key()]
	if !ok || known.comm != comm {
		known = named{comm: comm, name: nameOf(comm, func() []string {
			raw, _ := os.ReadFile(filepath.Join(dir, "cmdline"))
			return splitArguments(raw)
		})}
	}
	r.seen[p.key()] = known
	p.name = known.name
	return p, true
}

// ownMemory 一个进程自己占着的（不含与别的进程共用的、文件的）
func (r *Reader) ownMemory(p process) float64 {
	raw, err := os.ReadFile(filepath.Join(r.proc, strconv.Itoa(p.pid), "statm"))
	if err != nil {
		return 0
	}
	const resident, shared = 1, 2
	fields := strings.Fields(string(raw))
	if len(fields) <= shared {
		return 0
	}
	pages := number(fields[resident]) - min(number(fields[shared]), number(fields[resident]))
	return float64(pages) * float64(os.Getpagesize())
}

// number 认不出的当 0
func number(text string) uint64 {
	n, _ := strconv.ParseUint(text, 10, 64)
	return n
}
