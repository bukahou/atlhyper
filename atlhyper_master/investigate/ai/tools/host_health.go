package tools

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// hostHealthForModel 一台机器自己的盘、软 RAID、ZFS 的池、内存纠错，与节点页、机器页同一份
type hostHealthForModel struct {
	Reader model.HealthReaderState `json:"reader"`
	// WhyNone 没有数、不是新的数时为什么、怎么才有。没有写它才算看过了
	WhyNone string `json:"whyNone,omitempty"`
	// RestUnread 软 RAID、ZFS、内存纠错这一次没有查到：没有写出来的不等于没有
	RestUnread bool                `json:"arraysPoolsMemoryUnread,omitempty"`
	Tone       model.Tone          `json:"tone"`
	Worst      *model.HealthNote   `json:"worst,omitempty"`
	Disks      []diskHealthOfModel `json:"disks,omitempty"`

	Arrays []model.SoftArrayHealth `json:"softRaid,omitempty"`
	Pools  []model.PoolHealth      `json:"zfsPools,omitempty"`
	Memory *model.MemoryHealth     `json:"memory,omitempty"`
}

// diskHealthOfModel 一块盘。没有带的是盘没有给或读不到，⛔ 不当成 0
type diskHealthOfModel struct {
	Device   string                `json:"device"`
	Tone     model.Tone            `json:"tone"`
	WhyNone  string                `json:"whyNone,omitempty"` // 读不到的是为什么
	Findings []model.HealthFinding `json:"findings,omitempty"`
	Wear     *diskWearForModel     `json:"wear,omitempty"` // 机械盘没有
	*diskReadings
}

type diskWearForModel struct {
	State    model.DiskWearState `json:"state"`
	UsedPct  *float64            `json:"usedPct,omitempty"`
	DaysLeft *float64            `json:"daysLeft,omitempty"`
}

// diskReadings 点名看一台时才带的
type diskReadings struct {
	Model           string     `json:"model,omitempty"`
	Kind            string     `json:"kind,omitempty"`
	SizeBytes       int64      `json:"sizeBytes,omitempty"`
	Mounts          []string   `json:"mounts,omitempty"`
	ReadAt          *time.Time `json:"readAt,omitempty"`
	NotReadLately   bool       `json:"notReadLately,omitempty"` // 上面那一刻之后没有再读：盘在睡，或读盘的停了
	WrittenBytes    *float64   `json:"writtenBytes,omitempty"`
	WrittenDayBytes *float64   `json:"writtenLastDayBytes,omitempty"`
	Celsius         *float64   `json:"celsius,omitempty"`
	Reallocated     *int64     `json:"reallocatedSectors,omitempty"`
	Pending         *int64     `json:"pendingSectors,omitempty"`
	Uncorrectable   *int64     `json:"uncorrectable,omitempty"`
	SpareLeftPct    *float64   `json:"spareLeftPct,omitempty"`
	SpareLimitPct   *float64   `json:"spareLimitPct,omitempty"`
	PowerOnHours    *int64     `json:"powerOnHours,omitempty"`
}

// hostHealthNote 两个工具的说明里同一段
const hostHealthNote = "health 是机器自己的盘、软 RAID、ZFS 的池、内存纠错的健康（盘自己记着的 SMART，每小时读一次）：tone 是要点名的里面最要紧的，worst 是哪一样；" +
	"whyNone 写着为什么没有数、怎么才有，有它就是没看到，⛔ 不要说成盘没问题；findings 里 known 是第一次看见时就这样；" +
	"wear 是固态盘的寿命：usedPct 用掉百分之几（厂家说的写入量，会超过 100），daysLeft 照现在的写法还能用几天" +
	"（state：estimated 算出来的 / rough 估的，差得可能不少 / at_least 至少 / past 过了厂家说的 / too_early、barely_used 还说不准 / not_given 盘没有给）。"

var whyNoReader = map[model.HealthReaderState]string{
	model.HealthReaderOK:           "",
	model.HealthReaderNotInstalled: "读盘的小程序还没有写过东西",
	model.HealthReaderStopped:      "几个小时没有再读盘，给的是停之前的",
	model.HealthReaderSilent:       "没有打开读盘，或那台上装的程序是旧版本、还不会送",
	model.HealthReaderQueryFailed:  "这一次没有查到，过一会儿再查",
	model.HealthReaderOldStation:   "这个集群的 Station 是旧版本，还不会查",
	model.HealthReaderNotLinux:     "只有 Linux 的机器读得到",
}

var howToRead = map[model.HealthFix]string{
	"":                           "",
	model.HealthFixRerunInstall:  "到那台机器上再跑一次安装的命令就有",
	model.HealthFixCheckTimer:    "到那台机器上看 systemctl status atlhyper-machine-disks.timer",
	model.HealthFixEnableChart:   "安装包里把 agent.diskHealth.enabled 设成 true 就有",
	model.HealthFixCheckReader:   "看那台节点上读盘的 Pod（名字里带 disks）",
	model.HealthFixUpdateStation: "把 Station 更新到和 Master 一样的版本",
}

var whyDiskUnread = map[model.DiskUnread]string{
	"":              "",
	"usb":           "接在 USB 上，不问它：有的盒子会因此掉线",
	"network":       "网络上的盘",
	"unsupported":   "它不支持，虚拟机的盘多半这样",
	"smart_off":     "盘上的 SMART 关着",
	"refused":       "盘拒绝了",
	"no_answer":     "问了没有回答",
	"power_unknown": "分不清在不在睡，不去叫醒它",
	"asleep":        "在睡，不叫醒它；醒着时会读",
}

// hostHealthOf detail 为假时每块盘只带好不好、寿命，一次给很多台时用
func hostHealthOf(h *model.HostHealth, detail bool) *hostHealthForModel {
	out := &hostHealthForModel{Reader: h.Reader.State, WhyNone: whyNoReader[h.Reader.State], RestUnread: h.RestUnread, Tone: h.Tone, Worst: h.Worst, Arrays: h.Arrays, Pools: h.Pools, Memory: h.Memory}
	if how := howToRead[h.Reader.Fix]; how != "" {
		out.WhyNone += "。" + how
	}
	if h.Reader.State == model.HealthReaderOK && len(h.Disks) == 0 {
		out.WhyNone = "没有认出能读健康的盘"
	}
	for i := range h.Disks {
		d := &h.Disks[i]
		one := diskHealthOfModel{Device: d.Device, Tone: d.Tone, WhyNone: whyDiskUnread[d.Unread], Findings: d.Findings}
		if d.ReadAt == nil && one.WhyNone == "" {
			one.WhyNone = "没有读到，原因不清楚"
		}
		if d.ReadAt != nil && d.Wear.State != model.WearNone {
			one.Wear = &diskWearForModel{State: d.Wear.State, UsedPct: d.Wear.UsedPct, DaysLeft: d.Wear.Days}
		}
		if detail {
			one.diskReadings = &diskReadings{Model: d.Model, Kind: d.Kind, SizeBytes: d.SizeBytes, Mounts: d.Mounts, ReadAt: d.ReadAt, NotReadLately: d.Reused, WrittenBytes: d.WrittenBytes, WrittenDayBytes: d.WrittenDayBytes,
				Celsius: d.Celsius, Reallocated: d.Reallocated, Pending: d.Pending, Uncorrectable: d.Uncorrectable, SpareLeftPct: d.SpareLeftPct, SpareLimitPct: d.SpareLimitPct, PowerOnHours: d.PowerOnHours}
		}
		out.Disks = append(out.Disks, one)
	}
	return out
}
