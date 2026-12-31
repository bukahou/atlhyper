package model

import (
	"slices"

	"AtlHyper/model_v3/metrics"
)

// 一台机器（K8s 节点、不在 K8s 里的机器）的各块盘现在怎样：标题、结论、详情里每块盘的颜色、检测与容量预测都用这一个判断。
// 哪几个挂载点是同一块盘见 metrics.VolumesOf

// DiskRole 这块盘是做什么的
type DiskRole string

const (
	DiskRoleSystem DiskRole = "system" // 根分区所在，与 /var、kubelet、容器运行时放东西的分区：满了整台机器都受影响
	DiskRoleData   DiskRole = "data"
	DiskRoleBoot   DiskRole = "boot" // 启动分区：只有几百 MB，平时不显示，要注意了才写
)

// DiskRoles 全部取值
func DiskRoles() []DiskRole { return []DiskRole{DiskRoleSystem, DiskRoleData, DiskRoleBoot} }

// 数据盘多久会满、还剩多少才要注意。用了百分之几说明不了什么：很大的盘剩 15% 还有上千 GB，放着不动的一年也不会满
const (
	DataDiskWarnDays    = 30 // 照现在的速度这么多天内会满
	DataDiskCritDays    = 7
	DataDiskWarnLeftPct = 5.0 // 只剩不到百分之几
	DataDiskCritLeftPct = 2.0
)

// DataDiskLevel 数据盘的等级：days 是照现在的速度几天后满，说不出（历史不够、不涨）时为 nil，只看还剩多少
func DataDiskLevel(leftPct float64, days *float64) HardwareStatus {
	within := func(limit float64) bool { return days != nil && *days <= limit }
	switch {
	case leftPct < DataDiskCritLeftPct || within(DataDiskCritDays):
		return HardwareCrit
	case leftPct < DataDiskWarnLeftPct || within(DataDiskWarnDays):
		return HardwareWarn
	}
	return HardwareGood
}

// DiskOutlookState 与容量预测同一套（CapacityEta*）
type DiskOutlookState string

// DiskOutlook 一块盘照现在的速度大约哪天满
type DiskOutlook struct {
	// State 这块盘还没有预测的为 insufficient_data
	State DiskOutlookState `json:"state"`
	// Days 还有几天、FullAt 是哪一天（YYYY-MM-DD，UTC）；State 不是 days 时为 null、空串
	Days   *float64 `json:"days"`
	FullAt string   `json:"fullAt"`
}

// NodeVolume 一块盘
type NodeVolume struct {
	Mount string `json:"mount"`
	// OtherMounts 同一块盘还挂在哪几处；没有为空数组
	OtherMounts []string `json:"otherMounts"`
	Device      string   `json:"device"`
	FSType      string   `json:"fsType"`
	Role        DiskRole `json:"role"`
	// Primary 总览里说的系统盘是它（根分区，没有时最大的那块）
	Primary    bool    `json:"primary"`
	TotalBytes int64   `json:"totalBytes"`
	AvailBytes int64   `json:"availBytes"`
	UsagePct   float64 `json:"usagePct"`
	LeftPct    float64 `json:"leftPct"`
	Tone       Tone    `json:"tone"`
	// ReadBytesPerSec、WriteBytesPerSec 是它所在的整块盘的；说不出时为 null，原因在 IOAbsent
	ReadBytesPerSec  *float64          `json:"readBytesPerSec"`
	WriteBytesPerSec *float64          `json:"writeBytesPerSec"`
	IOAbsent         GaugeAbsentReason `json:"ioAbsent,omitempty"`
	// SharesDevice 同一块盘上还有别的分区（启动分区不算）：读写是几个分区一起的
	SharesDevice bool        `json:"sharesDevice"`
	Outlook      DiskOutlook `json:"outlook"`

	Level  HardwareStatus     `json:"-"`
	Volume metrics.DiskVolume `json:"-"`
}

// NeedsAttention 要注意了
func (v *NodeVolume) NeedsAttention() bool {
	return v.Level == HardwareWarn || v.Level == HardwareCrit
}

// DiskOutlookOf 一块盘的预测；没有的为 State = insufficient_data
type DiskOutlookOf func(v *metrics.DiskVolume) DiskOutlook

// NodeVolumesOf 一台机器的各块盘。outlook 为 nil 时都当还没有预测；磁盘这一类没采到时等级是 unknown
func NodeVolumesOf(nm *metrics.NodeMetrics, outlook DiskOutlookOf) []NodeVolume {
	volumes := nm.Volumes()
	onDevice := map[string]int{}
	for i := range volumes {
		if d := &nm.Disks[volumes[i].Row]; d.IOReadable() && !volumes[i].Boot { // 启动分区平时没有读写
			onDevice[metrics.BlockDevice(d.Device)]++
		}
	}
	out := make([]NodeVolume, 0, len(volumes))
	for i := range volumes {
		v := &volumes[i]
		d := &nm.Disks[v.Row]
		one := NodeVolume{Mount: v.Mount, OtherMounts: append([]string{}, v.Mounts[1:]...), Device: d.Device, FSType: d.FSType, Role: roleOf(v), Primary: v.Primary,
			TotalBytes: v.TotalBytes, AvailBytes: v.AvailBytes, UsagePct: v.UsagePct, LeftPct: v.LeftPct(), Volume: *v,
			Outlook: DiskOutlook{State: CapacityEtaInsufficient}, SharesDevice: onDevice[metrics.BlockDevice(d.Device)] > 1}
		if outlook != nil {
			one.Outlook = outlook(v)
		}
		one.Level = one.level()
		if slices.Contains(nm.Unavailable, metrics.SectionDisks) {
			one.Level = HardwareUnknown
		}
		one.Tone = ToneOfLevel(one.Level)
		one.io(nm, d)
		out = append(out, one)
	}
	return out
}

func roleOf(v *metrics.DiskVolume) DiskRole {
	switch {
	case v.System:
		return DiskRoleSystem
	case v.Boot:
		return DiskRoleBoot
	}
	return DiskRoleData
}

// level 系统盘与启动分区看用了多少，数据盘看多久会满、还剩多少
func (v *NodeVolume) level() HardwareStatus {
	if v.Role == DiskRoleData {
		return DataDiskLevel(v.LeftPct, v.Outlook.Days)
	}
	return ResourceLevel(v.UsagePct)
}

func (v *NodeVolume) io(nm *metrics.NodeMetrics, d *metrics.NodeDisk) {
	switch why := DiskIOUnavailableOf(d); {
	case slices.Contains(nm.Unavailable, metrics.SectionDisks):
		v.IOAbsent = GaugeAbsentUnavailable
	case why != "":
		v.IOAbsent = why
	case !nm.HasRates(metrics.SectionDisks):
		v.IOAbsent = GaugeAbsentPending
	default:
		read, write := d.ReadBytesPerSec, d.WriteBytesPerSec
		v.ReadBytesPerSec, v.WriteBytesPerSec = &read, &write
	}
}

// VolumeToName 要点名写出来的那块盘：系统盘有自己的数，这里是别的盘里最要紧的；都没有事时为 -1
func VolumeToName(volumes []NodeVolume) int {
	at := -1
	for i := range volumes {
		v := &volumes[i]
		if v.Primary || !v.NeedsAttention() {
			continue
		}
		if at < 0 || v.Level == HardwareCrit && volumes[at].Level != HardwareCrit {
			at = i
		}
	}
	return at
}
