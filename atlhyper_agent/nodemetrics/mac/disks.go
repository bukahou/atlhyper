package mac

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strings"

	dto "github.com/prometheus/client_model/go"
)

// 哪些不用去看：给库的参数。漏掉的由 disks 再挡一道
const (
	// HiddenMountPoints 系统自己的几个小卷、iOS 模拟器的运行环境、系统的密封扩展、Time Machine 的本地快照与正在备份的
	HiddenMountPoints = `^/(dev|System/Volumes/(VM|Preboot|Update|xarts|iSCPreboot|Hardware|BaseSystem|Recovery)|Library/Developer/CoreSimulator/.+|private/var/run/.+|Volumes/com[.]apple[.]TimeMachine[.]localsnapshots/.+|Volumes/[.]timemachine/.+)($|/)`
	// HiddenFSTypes 不是盘的；网络盘跟着谁登录着变，也不看
	HiddenFSTypes = `^(autofs|devfs|nullfs|nfs|smbfs|afpfs|webdav|ftp|cd9660|cddafs|udf)$`
)

const (
	rootMount = "/"
	dataMount = "/System/Volumes/Data"
	// systemMounts 下面的都是系统自己挂的
	systemMounts = "/System/Volumes/"
	apfs         = "apfs"
)

// Layout 盘是怎么摆的
type Layout struct {
	Physical map[string]bool   // 真的盘：disk0。磁盘映像也写成 diskN，不在里面
	Stores   map[string]string // APFS 的容器（也写成 diskN）→ 它所在的盘
}

// onDisk 一个 diskN 在哪块真的盘上；不在真的盘上时 ok 为假
func (l Layout) onDisk(name string) (disk string, ok bool) {
	if store, isContainer := l.Stores[name]; isContainer {
		name = store
	}
	return name, l.Physical[name]
}

var diskDevice = regexp.MustCompile(`^(?:/dev/)?(disk[0-9]+)(?:s[0-9]+)*$`)

// wholeDisk 去掉分区号；不是盘的（网络盘、快照）为空
func wholeDisk(device string) string {
	if m := diskDevice.FindStringSubmatch(device); m != nil {
		return m[1]
	}
	return ""
}

// wholeDisks 读数里提到了哪几个 diskN，系统在哪一个上
func (r reading) wholeDisks() (all []string, root string) {
	seen := map[string]bool{}
	for _, name := range []string{"node_filesystem_size_bytes", "node_disk_read_bytes_total"} {
		for _, m := range r[name].GetMetric() {
			disk := wholeDisk(label(m, "device"))
			if disk == "" {
				continue
			}
			seen[disk] = true
			if label(m, "mountpoint") == rootMount {
				root = disk
			}
		}
	}
	return slices.Sorted(maps.Keys(seen)), root
}

type volume struct {
	disk, mount, fsType string
	size, avail         float64
	readOnly            bool
}

func (r reading) volumes() []volume {
	type key struct{ device, mount string }
	values := func(name string) map[key]float64 {
		out := map[key]float64{}
		for _, m := range r[name].GetMetric() {
			out[key{label(m, "device"), label(m, "mountpoint")}] = m.GetGauge().GetValue()
		}
		return out
	}
	avail, purgeable, readOnly := values("node_filesystem_avail_bytes"), values("node_filesystem_purgeable_bytes"), values("node_filesystem_readonly")
	var out []volume
	for _, m := range r["node_filesystem_size_bytes"].GetMetric() {
		k := key{label(m, "device"), label(m, "mountpoint")}
		size := m.GetGauge().GetValue()
		out = append(out, volume{disk: wholeDisk(k.device), mount: k.mount, fsType: label(m, "fstype"), size: size,
			// 库的 purgeable 是「连随时能清掉的一起算，还能用多少」（NSURLVolumeAvailableCapacityForImportantUsageKey），与访达写的可用相同：
			// 本地快照、缓存占着的不算用掉。问不到时为 0
			avail: min(max(avail[k], purgeable[k]), size), readOnly: readOnly[k] == 1})
	}
	return out
}

// spaces 一块空间只留一行。APFS 的几个卷共用容器的空间，每个卷报的大小与可用都是整个容器的
func spaces(volumes []volume, layout Layout) []volume {
	shared := map[string][]volume{}
	for _, v := range volumes {
		disk, real := layout.onDisk(v.disk)
		if v.disk == "" || !real {
			continue
		}
		key := v.disk
		if v.fsType != apfs { // 别的文件系统一个分区一块空间
			key += " " + v.mount
		}
		v.disk = disk
		shared[key] = append(shared[key], v)
	}
	var out []volume
	for _, key := range slices.Sorted(maps.Keys(shared)) {
		if v, ok := oneOf(shared[key]); ok {
			out = append(out, v)
		}
	}
	return out
}

// oneOf 用哪个卷代表这块空间：系统所在的写成 /，别的取名字排在最前面的；只有系统自己挂的、只能读的不要
func oneOf(volumes []volume) (volume, bool) {
	named := slices.DeleteFunc(slices.Clone(volumes), func(v volume) bool { return strings.HasPrefix(v.mount, systemMounts) })
	if len(named) == 0 {
		return volume{}, false
	}
	one := slices.MinFunc(named, func(a, b volume) int { return cmp.Compare(a.mount, b.mount) })
	for _, v := range volumes {
		one.avail = max(one.avail, v.avail)
	}
	if one.mount != rootMount {
		return one, slices.ContainsFunc(named, func(v volume) bool { return !v.readOnly })
	}
	// 系统卷本来就是只能读的；真的写不进去要看放数据的那个卷
	one.readOnly = slices.ContainsFunc(volumes, func(v volume) bool { return v.mount == dataMount && v.readOnly })
	return one, true
}

// drives 库给的每块盘的几样。没有等待与忙的时间，IO 占用率、队列在 Mac 上没有
var drives = []string{
	"node_disk_read_bytes_total", "node_disk_written_bytes_total", "node_disk_reads_completed_total", "node_disk_writes_completed_total",
	"node_disk_read_time_seconds_total", "node_disk_write_time_seconds_total",
}

func (r reading) disks(out reading, layout Layout) {
	for _, v := range spaces(r.volumes(), layout) {
		labels := []string{"device", "/dev/" + v.disk, "fstype", v.fsType, "mountpoint", v.mount} // 设备写成真的盘：读写记在它上面，两边才对得上
		readOnly := 0.0
		if v.readOnly {
			readOnly = 1
		}
		out.gauge("node_filesystem_size_bytes", v.size, labels...)
		out.gauge("node_filesystem_avail_bytes", v.avail, labels...)
		out.gauge("node_filesystem_readonly", readOnly, labels...)
	}
	for _, name := range drives {
		out.keep(r[name], func(m *dto.Metric) bool { return layout.Physical[label(m, "device")] })
	}
}

// keep 原样留下一部分
func (r reading) keep(family *dto.MetricFamily, wanted func(*dto.Metric) bool) {
	var kept []*dto.Metric
	for _, m := range family.GetMetric() {
		if wanted(m) {
			kept = append(kept, m)
		}
	}
	if len(kept) > 0 {
		r[family.GetName()] = &dto.MetricFamily{Name: family.Name, Help: family.Help, Type: family.Type, Metric: kept}
	}
}
