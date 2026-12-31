package metrics

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

// 一台机器有几块盘：采集每个挂载点给一行，同一个分区挂在几处就有几行，说的是同一份空间，只算一块。
// 节点页、检测、容量预测都按这里分

// remoteFSTypes 不在这台机器上的：网络盘、虚拟机与宿主机共享的目录、几处合起来的目录
var remoteFSTypes = []string{
	"nfs", "nfs4", "cifs", "smb3", "smbfs", "afs", "afpfs", "ceph", "glusterfs", "lustre", "beegfs", "orangefs", "webdav", "davfs",
	"9p", "virtiofs", "vboxsf", "vmhgfs", "prl_fs", "drvfs", "mergerfs",
}

// notDiskFSTypes 不是盘的：内存盘、容器的叠加层、只读镜像与光盘、固件变量
var notDiskFSTypes = []string{"tmpfs", "devtmpfs", "ramfs", "overlay", "squashfs", "erofs", "iso9660", "udf", "efivarfs"}

// fuseFSPrefix 用户态的文件系统（sshfs、rclone、mergerfs……）写成 fuse.<名字>；fuseblk 是用户态驱动读的本机分区（NTFS 常这样），没有这个点
const fuseFSPrefix = "fuse."

// NotLocalFSTypes 不算这台机器的盘的文件系统；另外以 LocalFSExcludedPrefix 开头的也不算
func NotLocalFSTypes() []string { return append(slices.Clone(notDiskFSTypes), remoteFSTypes...) }

// LocalFSExcludedPrefix 以它开头的文件系统不算这台机器的盘
const LocalFSExcludedPrefix = fuseFSPrefix

// Local 是挂在这台机器自己的盘上的一个分区：没有挂载点的块设备、网络盘、内存盘不是
func (d *NodeDisk) Local() bool {
	return d.MountPoint != "" && !strings.HasPrefix(d.FSType, fuseFSPrefix) && !slices.Contains(notDiskFSTypes, d.FSType) && !slices.Contains(remoteFSTypes, d.FSType)
}

// DiskVolume 一块盘：一份空间，不管挂在几处
type DiskVolume struct {
	// Mount 用哪个挂载点叫它：有 / 用 /，否则最短的，一样短的按字母。Mounts 是全部，它在最前面
	Mount  string
	Mounts []string
	// Row 用它的读写、只读这些的那一行在 NodeMetrics.Disks 里的下标；Rows 是全部
	Row  int
	Rows []int
	// System 系统放东西的：根分区，与 /var、kubelet、容器运行时的分区；别的是数据盘。Boot 启动分区，只有几百 MB，平时不看
	System, Boot bool
	// Primary 主磁盘（NodeMetrics.PrimaryDiskIndex）在它上面：一台机器只有一块，总览里说的「系统盘」是它
	Primary bool
	// Shared 一个池里的几个数据集合起来算的（ZFS）：读写对不上哪一块
	Shared bool

	TotalBytes, AvailBytes int64
	UsagePct               float64
}

// LeftPct 还剩百分之几
func (v *DiskVolume) LeftPct() float64 {
	if v.TotalBytes <= 0 {
		return 100 - v.UsagePct
	}
	return float64(v.AvailBytes) / float64(v.TotalBytes) * 100
}

// Has 挂在这里的是不是它
func (v *DiskVolume) Has(mount string) bool { return slices.Contains(v.Mounts, mount) }

// systemPath 系统放东西的地方单独一个分区时挂在哪里：/var 与 /var/log（Pod 的日志也写在这里）、kubelet、各家容器运行时
var systemPath = regexp.MustCompile(`^/(var|var/log(/pods|/containers)?|var/lib|var/lib/(kubelet|containerd|docker|containers|crio|cri-o|k0s|rancher(/.+)?))$`)

func bootMount(mount string) bool { return mount == "/boot" || strings.HasPrefix(mount, "/boot/") }

const zfs = "zfs"

// sameSpace 是不是同一份空间。同一个设备挂在几处（绑定挂载、btrfs 的子卷）写的是同一个设备名，大小也一样；
// 大小不一样的是同一个名字先后给了两块盘（拔了又插）
func sameSpace(a, b *NodeDisk) bool {
	const rounding = 1 << 20 // 都来自 statfs，平均过的只差浮点的零头
	return a.Device != "" && a.Device == b.Device && a.FSType == b.FSType && max(a.TotalBytes-b.TotalBytes, b.TotalBytes-a.TotalBytes) < rounding
}

// VolumesOf 这些行是哪几块盘：系统盘在前，再按挂载点的名字。认不出是不是同一块的各算各的
func VolumesOf(disks []NodeDisk) []DiskVolume {
	m := NodeMetrics{Disks: disks}
	primary := m.PrimaryDiskIndex()
	var groups [][]int
	pools := map[string][]int{}
	for i := range disks {
		d := &disks[i]
		if !d.Local() {
			continue
		}
		if d.FSType == zfs { // 设备写成「池/数据集」
			pool, _, _ := strings.Cut(d.Device, "/")
			pools[pool] = append(pools[pool], i)
			continue
		}
		at := slices.IndexFunc(groups, func(g []int) bool { return sameSpace(&disks[g[0]], d) })
		if at < 0 {
			groups = append(groups, []int{i})
			continue
		}
		groups[at] = append(groups[at], i)
	}
	out := make([]DiskVolume, 0, len(groups)+len(pools))
	for _, rows := range groups {
		d := &disks[rows[0]]
		out = append(out, volumeOf(disks, rows, d.TotalBytes, d.AvailBytes, d.UsagePct, primary))
	}
	for _, rows := range pools {
		out = append(out, poolVolumes(disks, rows, primary)...)
	}
	slices.SortFunc(out, func(a, b DiskVolume) int {
		return cmp.Or(rank(&a)-rank(&b), strings.Compare(a.Mount, b.Mount))
	})
	return out
}

// rank 主磁盘最前，再是别的系统分区、数据盘，启动分区最后
func rank(v *DiskVolume) int {
	switch {
	case v.Primary:
		return 0
	case v.System:
		return 1
	case v.Boot:
		return 3
	}
	return 2
}

func volumeOf(disks []NodeDisk, rows []int, total, avail int64, usagePct float64, primary int) DiskVolume {
	v := DiskVolume{Rows: rows, TotalBytes: total, AvailBytes: avail, UsagePct: usagePct}
	slices.SortStableFunc(rows, func(a, b int) int { return byName(disks[a].MountPoint, disks[b].MountPoint) })
	boot := true
	for _, i := range rows {
		mount := disks[i].MountPoint
		if !slices.Contains(v.Mounts, mount) {
			v.Mounts = append(v.Mounts, mount)
		}
		v.Primary = v.Primary || i == primary
		v.System = v.System || v.Primary || mount == "/" || systemPath.MatchString(mount)
		boot = boot && bootMount(mount)
	}
	v.Row, v.Mount, v.Boot = rows[0], v.Mounts[0], boot && !v.System
	return v
}

func byName(a, b string) int { return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b)) }

// ownQuota 数据集的可用比池里最多的少这么多，说明单独给它定了上限
const ownQuota = 0.95

// poolVolumes 一个 ZFS 的池：每个数据集报的大小是「自己用掉的 + 池里还剩的」，还剩的是同一份，合成一块；
// 单独定了上限的数据集自己会先满，另外再列一块
func poolVolumes(disks []NodeDisk, rows []int, primary int) []DiskVolume {
	var used, avail int64
	counted := map[string]bool{}
	for _, i := range rows {
		d := &disks[i]
		avail = max(avail, d.AvailBytes)
		if !counted[d.Device] {
			counted[d.Device], used = true, used+d.TotalBytes-d.AvailBytes
		}
	}
	var pool []int
	own := map[string][]int{}
	for _, i := range rows {
		if d := &disks[i]; float64(d.AvailBytes) < ownQuota*float64(avail) {
			own[d.Device] = append(own[d.Device], i)
		} else {
			pool = append(pool, i)
		}
	}
	whole := volumeOf(disks, pool, used+avail, avail, usedPct(used, used+avail), primary)
	whole.Shared = true
	out := []DiskVolume{whole}
	for _, list := range own {
		d := &disks[list[0]]
		one := volumeOf(disks, list, d.TotalBytes, d.AvailBytes, d.UsagePct, primary)
		one.Shared = true
		out = append(out, one)
	}
	return out
}

func usedPct(used, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return roundTo(min(max(float64(used)/float64(total)*100, 0), 100), 2)
}

// Volumes 这台机器有哪几块盘
func (m *NodeMetrics) Volumes() []DiskVolume { return VolumesOf(m.Disks) }

// PrimaryVolume 主磁盘（PrimaryDiskIndex）所在的那块盘；没有为 nil
func (m *NodeMetrics) PrimaryVolume() *DiskVolume {
	for _, v := range m.Volumes() {
		if v.Primary {
			return &v
		}
	}
	return nil
}

// blockDeviceName 读写计数里的名字：/dev/ 下面没有再分目录的
var blockDeviceName = regexp.MustCompile(`^(/dev/)?[^/]+$`)

// IOReadable 说得出这一行的读写：设备名对得上读写计数的那一侧。LVM 的卷、只写着 /dev/root 又认不出的、ZFS 的数据集对不上，那几个数是 0，不是真的 0
func (d *NodeDisk) IOReadable() bool {
	return !d.IOUnknown && !d.DeviceMapperVolume() && d.FSType != zfs && blockDeviceName.MatchString(d.Device)
}
