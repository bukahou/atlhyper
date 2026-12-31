package programs

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"AtlHyper/model_v3/metrics"
)

// tree 内核按组记的账。v2 是一棵；v1 一样东西一棵，另有一棵 systemd 自己的，各个服务都在上面
type tree struct {
	groups  string // 从哪一棵看有哪些组、里面有哪些进程
	cpu     string // v1 的 CPU；v2 为空
	memory  string // v1 的内存；v2 为空
	devices string // /sys/dev/block
	real    map[string]bool
}

// group 一个服务、一个登录会话、一个容器，或所有的 Pod；连同它下面的各层
type group struct {
	path string
	kind metrics.ProgramKind
	key  metrics.ProgramKey // 登录会话的为空：里面的程序不分是谁、哪一次登录的，合起来看
}

// openTree 认这台机器上是哪一种；都不是时 ok 为假
func openTree(sys string) (t tree, ok bool) {
	root := filepath.Join(sys, "fs", "cgroup")
	t = tree{devices: filepath.Join(sys, "dev", "block"), real: map[string]bool{}}
	if exists(filepath.Join(root, "cgroup.controllers")) {
		t.groups = root
		return t, true
	}
	t.groups, t.cpu, t.memory = filepath.Join(root, "systemd"), filepath.Join(root, "cpuacct"), filepath.Join(root, "memory")
	return t, exists(filepath.Join(t.groups, "cgroup.procs"))
}

func (t tree) v2() bool { return t.cpu == "" }

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// 目录名认是什么
var (
	podsDir      = regexp.MustCompile(`^(.+-)?kubepods([.]slice)?$`)
	containerDir = regexp.MustCompile(`^(?:[a-z-]+-)?([0-9a-f]{64})(?:[.]scope)?$`)
	conmonDir    = regexp.MustCompile(`-conmon-[0-9a-f]{64}[.]scope$`) // Podman 给每个容器另起的一个看着它的程序
	transientDir = regexp.MustCompile(`^run-(r[0-9a-f]+|u[0-9]+|p[0-9]+-i[0-9]+)[.](service|scope)$`)
	kernelUnit   = regexp.MustCompile(`[.](mount|automount|swap|socket)$`)
)

const (
	userSlice = "user.slice"
	service   = ".service"
	scope     = ".scope"
)

// list 有哪些组。Pod 不往下看：它们自己的用量在别处
func (t tree) list() []group {
	var out []group
	t.walk("", false, &out)
	return out
}

func (t tree) walk(dir string, user bool, out *[]group) {
	for _, name := range t.children(dir) {
		path := filepath.Join(dir, name)
		session := group{path: path, kind: metrics.ProgramSession}
		switch {
		case podsDir.MatchString(name):
			*out = append(*out, group{path: path, kind: metrics.ProgramPods, key: metrics.ProgramKey{Pods: true}})
		case conmonDir.MatchString(name), transientDir.MatchString(name):
			*out = append(*out, session)
		case containerDir.MatchString(name):
			*out = append(*out, group{path: path, kind: metrics.ProgramContainer, key: metrics.ProgramKey{Container: containerDir.FindStringSubmatch(name)[1]}})
		case kernelUnit.MatchString(name):
		case strings.HasPrefix(name, "user@"): // 登录的人自己的 systemd，下面还有他的各个服务
			t.walk(path, true, out)
		case user && (strings.HasSuffix(name, scope) || strings.HasPrefix(name, "app-")): // 桌面上开的程序，名字里带着进程号
			*out = append(*out, session)
		case strings.HasSuffix(name, service), strings.HasSuffix(name, scope):
			*out = append(*out, group{path: path, kind: metrics.ProgramService, key: metrics.ProgramKey{Unit: strings.ReplaceAll(name, `\x2d`, "-")}})
		default:
			t.walk(path, user || name == userSlice, out)
		}
	}
}

// children 下面有哪几层。目录的链接数是下面的目录数加 2，没有的就不用列
func (t tree) children(dir string) []string {
	path := filepath.Join(t.groups, dir)
	if info, err := os.Stat(path); err != nil || !info.IsDir() || leaf(info) {
		return nil
	}
	entries, _ := os.ReadDir(path)
	var out []string
	for _, entry := range entries {
		if entry.IsDir() {
			out = append(out, entry.Name())
		}
	}
	return out
}

func leaf(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Nlink == 2
}

// pids 这一组连同下面各层的进程
func (t tree) pids(path string) []int {
	raw, _ := os.ReadFile(filepath.Join(t.groups, path, "cgroup.procs"))
	var out []int
	for line := range strings.Lines(string(raw)) {
		if pid, err := strconv.Atoi(strings.TrimSpace(line)); err == nil && pid > 0 { // 0 是别的进程命名空间里的，看不到
			out = append(out, pid)
		}
	}
	for _, name := range t.children(path) {
		out = append(out, t.pids(filepath.Join(path, name))...)
	}
	return out
}

// cpuUsed 起来以后一共用了多少微秒；这台机器没有按组记的时 ok 为假
func (t tree) cpuUsed(path string) (used float64, ok bool) {
	if t.v2() {
		return field(filepath.Join(t.groups, path, "cpu.stat"), "usage_usec")
	}
	raw, err := os.ReadFile(filepath.Join(t.cpu, path, "cpuacct.usage"))
	return float64(number(strings.TrimSpace(string(raw)))) / 1000, err == nil // 纳秒
}

// memoryUsed 占着多少字节。文件缓存与随时能还的内核缓存不算：内存不够时先腾出来的就是它们，机器的「用了多少」也不算
func (t tree) memoryUsed(path string) (float64, bool) {
	dir, whole, prefix := filepath.Join(t.groups, path), "memory.current", ""
	if !t.v2() {
		dir, whole, prefix = filepath.Join(t.memory, path), "memory.usage_in_bytes", "total_"
	}
	raw, err := os.ReadFile(filepath.Join(dir, whole))
	if err != nil {
		return 0, false
	}
	used := float64(number(strings.TrimSpace(string(raw))))
	cached, _ := field(filepath.Join(dir, "memory.stat"), prefix+"inactive_file", prefix+"active_file", "slab_reclaimable")
	return max(0, used-cached), true
}

// diskUsed 起来以后一共读、写了多少字节；v1 没有，v2 也要系统打开了才有
func (t tree) diskUsed(path string) (read, written float64, ok bool) {
	if !t.v2() {
		return 0, 0, false
	}
	raw, err := os.ReadFile(filepath.Join(t.groups, path, "io.stat"))
	if err != nil {
		return 0, 0, false
	}
	for line := range strings.Lines(string(raw)) {
		fields := strings.Fields(line)
		if len(fields) < 2 || !t.realDisk(fields[0]) {
			continue
		}
		for _, f := range fields[1:] {
			name, value, _ := strings.Cut(f, "=")
			switch name {
			case "rbytes":
				read += float64(number(value))
			case "wbytes":
				written += float64(number(value))
			}
		}
	}
	return read, written, true
}

// realDisk 是不是真的一块盘。LVM、RAID 叠在盘上面，同一次读写两边各记一遍；loop 是文件，zram 是内存
func (t tree) realDisk(number string) bool {
	if is, known := t.real[number]; known {
		return is
	}
	link, err := os.Readlink(filepath.Join(t.devices, number))
	name := filepath.Base(link)
	is := err == nil
	for _, prefix := range []string{"loop", "ram", "zram", "nbd"} {
		is = is && !strings.HasPrefix(name, prefix)
	}
	if below, _ := os.ReadDir(filepath.Join(t.devices, number, "slaves")); len(below) > 0 {
		is = false
	}
	t.real[number] = is
	return is
}

// field 「名字 数」一行一个的文件里的几个，加起来
func field(path string, names ...string) (sum float64, ok bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	for line := range strings.Lines(string(raw)) {
		if fields := strings.Fields(line); len(fields) > 1 && slices.Contains(names, fields[0]) {
			sum, ok = sum+float64(number(fields[1])), true
		}
	}
	return sum, ok
}
