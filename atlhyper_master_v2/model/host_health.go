package model

import (
	"time"

	"AtlHyper/model_v3/metrics"
)

// HostHealth 一台机器上会坏的东西：每块盘自己记着的健康（SMART），软 RAID、ZFS 的池、内存纠错有的才有。
// 与 volumes（空间、读写）说的是同一批盘：disks[].mounts 写出上面挂着哪几处
type HostHealth struct {
	Reader HealthReader `json:"reader"`
	// RestUnread 软 RAID、ZFS、内存纠错这一次没有查到：没有列出来的不等于没有
	RestUnread bool `json:"restUnread"`
	// Tone 要点名的里面最要紧的；都没有事为 ok，一样都读不到为 unknown
	Tone Tone `json:"tone"`
	// Worst 清单、首页点名写它：盘自己说要坏了、少了盘……。早就这样、又不要紧的不点名；都没有为 null
	Worst  *HealthNote       `json:"worst"`
	Disks  []DiskHealth      `json:"disks"` // 要坏的在前，读不到的最后
	Arrays []SoftArrayHealth `json:"arrays"`
	Pools  []PoolHealth      `json:"pools"`
	Memory *MemoryHealth     `json:"memory"` // 没有纠错功能的机器为 null
}

// HealthReaderState 每块盘的健康读到没有
type HealthReaderState string

// HealthFix 怎么才有
type HealthFix string

// HealthReader 读到没有、怎么才有
type HealthReader struct {
	State HealthReaderState `json:"state"`
	Fix   HealthFix         `json:"fix"` // 用不着做什么的为空串
}

const (
	HealthReaderOK           HealthReaderState = metrics.DiskReaderOK
	HealthReaderNotInstalled HealthReaderState = metrics.DiskReaderNotInstalled // 会送的 Agent 在，读盘的小程序没有写过
	HealthReaderStopped      HealthReaderState = metrics.DiskReaderStopped      // 几个小时没有再读，下面的是停之前的
	HealthReaderSilent       HealthReaderState = metrics.DiskReaderSilent       // 没有打开，或那台上的 Agent 还不会送
	HealthReaderQueryFailed  HealthReaderState = metrics.DiskReaderNotSeen
	HealthReaderOldStation   HealthReaderState = "old_station"
	HealthReaderNotLinux     HealthReaderState = "not_linux"

	HealthFixRerunInstall  HealthFix = "rerun_install" // 外面的机器：再跑一次安装的命令
	HealthFixCheckTimer    HealthFix = "check_timer"   // 外面的机器：看那个定时器为什么没有跑
	HealthFixEnableChart   HealthFix = "enable_chart"  // 节点：安装包里打开 agent.diskHealth.enabled
	HealthFixCheckReader   HealthFix = "check_reader"  // 节点：看读盘的那个 Pod
	HealthFixUpdateStation HealthFix = "update_station"
)

// HealthReaderStates 全部取值
func HealthReaderStates() []HealthReaderState {
	return []HealthReaderState{HealthReaderOK, HealthReaderNotInstalled, HealthReaderStopped, HealthReaderSilent, HealthReaderQueryFailed, HealthReaderOldStation, HealthReaderNotLinux}
}

// HealthFixes 全部取值
func HealthFixes() []HealthFix {
	return []HealthFix{"", HealthFixRerunInstall, HealthFixCheckTimer, HealthFixEnableChart, HealthFixCheckReader, HealthFixUpdateStation}
}

// HealthCode 哪一样不对
type HealthCode string

const (
	HealthReadOnly          HealthCode = "read_only"          // 盘已经只能读
	HealthFailing           HealthCode = "failing"            // 盘自己说要坏了
	HealthSectorsGrowing    HealthCode = "sectors_growing"    // 读不出的变多：from → value
	HealthArrayInactive     HealthCode = "array_inactive"     // 软 RAID 没有起来
	HealthArrayMissing      HealthCode = "array_missing"      // 少几块盘：value
	HealthPoolFailed        HealthCode = "pool_failed"        // ZFS 的池用不了
	HealthPoolDegraded      HealthCode = "pool_degraded"      // ZFS 的池少了盘
	HealthMemoryUncorrected HealthCode = "memory_uncorrected" // 一天里纠不回来几次：value
	HealthSpareLow          HealthCode = "spare_low"          // 备用块低过盘自己定的线：value、from 是百分比
	HealthWearingOut        HealthCode = "wearing_out"        // 照这样几天到头：value
	HealthWearHigh          HealthCode = "wear_high"          // 寿命用掉百分之几：value
	HealthMemoryCorrected   HealthCode = "memory_corrected"   // 一天里纠了几次：value
	HealthSectorsBad        HealthCode = "sectors_bad"        // 有几个读不出的，没有变多：value。只标在页面上
)

// HealthCodes 全部取值，同样要紧时先说前面的
func HealthCodes() []HealthCode {
	return []HealthCode{HealthReadOnly, HealthFailing, HealthSectorsGrowing, HealthArrayInactive, HealthArrayMissing, HealthPoolFailed, HealthPoolDegraded, HealthMemoryUncorrected,
		HealthSpareLow, HealthWearingOut, HealthWearHigh, HealthMemoryCorrected, HealthSectorsBad}
}

// 什么时候算
const (
	HealthWearWarnPct     = 90
	HealthWearOutDays     = 90 // 照这样三个月内到头
	HealthGrowingDays     = 7  // 变多之后这么久没有再多，就不再说在变多
	HealthMemoryPerDay    = 10 // 一天里纠了这么多次才算变多（mcelog 的默认也是一天十次）
	HealthWearRoughPct    = 5  // 寿命用掉这么多才估大概还能用多久
	HealthWearWatchDays   = 7  // 至少看这么久才说还能用多久
	HealthReadingOldHours = 36 // 读数旧过这么久，说不出最近一天写了多少
)

// HealthFinding 一样不对
type HealthFinding struct {
	Code  HealthCode `json:"code"`
	Tone  Tone       `json:"tone"`
	Value *float64   `json:"value"`
	From  *float64   `json:"from"`
	// Known 从第一次看见就这样：只标在页面上，不提醒
	Known bool `json:"known"`
}

// HealthNote 一台机器上最要紧的那一样
type HealthNote struct {
	Part    HealthPart    `json:"part"`
	Name    string        `json:"name"` // sda、md0、池的名字；内存为空串
	Model   string        `json:"model"`
	Finding HealthFinding `json:"finding"`
	More    int           `json:"more"` // 另外还有几样东西也要点名
}

// HealthPart 是哪一种东西
type HealthPart string

const (
	HealthPartDisk   HealthPart = "disk"
	HealthPartArray  HealthPart = "array"
	HealthPartPool   HealthPart = "pool"
	HealthPartMemory HealthPart = "memory"
)

// HealthParts 全部取值
func HealthParts() []HealthPart {
	return []HealthPart{HealthPartDisk, HealthPartArray, HealthPartPool, HealthPartMemory}
}

// DiskHealth 一块盘。没有给的为 null，⛔ 不当成 0
type DiskHealth struct {
	Device    string          `json:"device"`
	Model     string          `json:"model"`
	Kind      string          `json:"kind"` // hdd / ssd / nvme
	SizeBytes int64           `json:"sizeBytes"`
	Mounts    []string        `json:"mounts"` // volumes 里在这块盘上的（mount）；LVM、软 RAID 的对不上，为空数组
	Tone      Tone            `json:"tone"`   // 读不到的为 unknown
	Findings  []HealthFinding `json:"findings"`
	// Unread 读不到的是为什么：usb / network / unsupported / smart_off / refused / no_answer / power_unknown / asleep；读到了为空串
	Unread DiskUnread `json:"unread"`
	// ReadAt 下面这些是什么时候读的，没有读到过为 null。Reused 是沿用的：盘在睡，或读盘的停了
	ReadAt *time.Time `json:"readAt"`
	Reused bool       `json:"reused"`
	Wear   DiskWear   `json:"wear"`

	WrittenBytes    *float64 `json:"writtenBytes"`    // 出厂以来
	WrittenDayBytes *float64 `json:"writtenDayBytes"` // 最近一天；还没有看满一天、最近没有读过为 null
	ReadBytes       *float64 `json:"readBytes"`
	Celsius         *float64 `json:"celsius"`
	Reallocated     *int64   `json:"reallocated"`
	Pending         *int64   `json:"pending"`
	Uncorrectable   *int64   `json:"uncorrectable"`
	SpareLeftPct    *float64 `json:"spareLeftPct"`
	SpareLimitPct   *float64 `json:"spareLimitPct"`
	PowerOnHours    *int64   `json:"powerOnHours"`
}

// DiskUnread 一块盘读不到的是为什么，与读盘的小程序写下的（atlhyper_agent/diskhealth.Reason）同一套
type DiskUnread string

// DiskUnreads 全部取值
func DiskUnreads() []DiskUnread {
	return []DiskUnread{"", "usb", "network", "unsupported", "smart_off", "refused", "no_answer", "power_unknown", "asleep"}
}

// DiskWearState 还能用多久说不说得出
type DiskWearState string

const (
	WearNone     DiskWearState = "none"      // 机械盘没有这一说
	WearNotGiven DiskWearState = "not_given" // 盘没有给：未知
	WearTooEarly DiskWearState = "too_early" // 还说不准：看的时间不够长，或还没有变过
	// WearBarelyUsed 用得很少，还说不准：不到 HealthWearRoughPct，照它推差得太多
	WearBarelyUsed DiskWearState = "barely_used"
	// WearRough 估的：照用掉百分之几时一共写了多少、平均每天写多少推，大约 days 天
	WearRough     DiskWearState = "rough"
	WearAtLeast   DiskWearState = "at_least"  // 只变过一次：至少还能用 days 天
	WearEstimated DiskWearState = "estimated" // 照这样还能用 days 天
	WearPast      DiskWearState = "past"      // 过了厂家说的
)

// DiskWearStates 全部取值
func DiskWearStates() []DiskWearState {
	return []DiskWearState{WearNone, WearNotGiven, WearTooEarly, WearBarelyUsed, WearRough, WearAtLeast, WearEstimated, WearPast}
}

// DiskWear 寿命
type DiskWear struct {
	State       DiskWearState `json:"state"`
	UsedPct     *float64      `json:"usedPct"` // 用掉百分之几，会超过 100；没有给为 null
	Days        *float64      `json:"days"`    // rough、at_least、estimated 才有
	WatchedDays float64       `json:"watchedDays"`
}

// SoftArrayHealth 一组软 RAID
type SoftArrayHealth struct {
	metrics.SoftArray
	Tone     Tone            `json:"tone"`
	Findings []HealthFinding `json:"findings"`
}

// PoolHealth ZFS 的一个池
type PoolHealth struct {
	metrics.StoragePool
	Tone     Tone            `json:"tone"`
	Findings []HealthFinding `json:"findings"`
}

// MemoryHealth 内存纠错：两个数是开机以来的
type MemoryHealth struct {
	metrics.MemoryErrors
	Tone     Tone            `json:"tone"`
	Findings []HealthFinding `json:"findings"`
}
