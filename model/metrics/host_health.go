package metrics

import "time"

// HostHealth 一台机器上会坏的东西现在怎样：每块盘自己记着的健康（SMART），软 RAID、ZFS 的池、内存纠错有的才有
type HostHealth struct {
	// Reader 每块盘的健康读到没有：DiskReader*。不是 DiskReaderOK 时 Disks 可以是上一次读到的，也可以是空的
	Reader string `json:"reader"`
	// RestUnread 软 RAID、ZFS、内存纠错这一次没有查到：没有写出来的不等于没有
	RestUnread bool `json:"restUnread,omitempty"`

	Disks  []DiskHealth  `json:"disks,omitempty"`
	Arrays []SoftArray   `json:"arrays,omitempty"`
	Pools  []StoragePool `json:"pools,omitempty"`
	Memory *MemoryErrors `json:"memory,omitempty"` // 没有纠错功能的机器为 nil
}

// 除了 DiskReaderNotInstalled、DiskReaderStopped 之外的几种
const (
	DiskReaderOK      = "ok"
	DiskReaderSilent  = "no_data"      // 一条都没有送来：没有打开，或那台上的 Agent 还不会送
	DiskReaderNotSeen = "query_failed" // 这一次没有查到
)

// DiskHealth 一块盘。没有给的为 nil，⛔ 不当成 0
type DiskHealth struct {
	Device    string `json:"device"` // 内核给的名字：sda、nvme0n1
	Model     string `json:"model,omitempty"`
	Kind      string `json:"kind,omitempty"` // hdd、ssd、nvme
	SizeBytes int64  `json:"sizeBytes,omitempty"`

	Unread string `json:"unread,omitempty"` // 读不到的是为什么（atlhyper_agent/diskhealth.Reason）
	// ReadAt 下面这些是什么时候读的：在睡的盘照样送来，是上一次读到的那一份。没有读到过为 nil
	ReadAt *time.Time `json:"readAt,omitempty"`
	State  string     `json:"state,omitempty"` // 盘自己怎么说：HardwareOK、HardwarePredictedToFail、HardwareFailed

	EnduranceUsed *float64 `json:"enduranceUsed,omitempty"` // 寿命用掉几分之几，1 = 厂家说的用完了；会超过 1
	WrittenBytes  *float64 `json:"writtenBytes,omitempty"`  // 出厂以来
	ReadBytes     *float64 `json:"readBytes,omitempty"`
	Celsius       *float64 `json:"celsius,omitempty"`
	PowerOnHours  *int64   `json:"powerOnHours,omitempty"`
	SpareLeft     *float64 `json:"spareLeft,omitempty"`  // 备用块还剩几分之几
	SpareLimit    *float64 `json:"spareLimit,omitempty"` // 盘自己定的线

	Reallocated   *int64 `json:"reallocated,omitempty"`   // 换掉了的扇区
	Pending       *int64 `json:"pending,omitempty"`       // 读不出、等着换的扇区
	Uncorrectable *int64 `json:"uncorrectable,omitempty"` // 救不回来的：机械盘、SATA 固态盘是扇区数，NVMe 是出过几次
}

// SoftArray 一组软 RAID（mdadm）
type SoftArray struct {
	Name     string `json:"name"`  // md0
	State    string `json:"state"` // active、inactive、recovering、resync、check
	Active   int    `json:"active"`
	Required int    `json:"required"` // 该有几块
	Failed   int    `json:"failed,omitempty"`
	Spare    int    `json:"spare,omitempty"`
	// SyncedPct 重建、核对到百分之几；不在做为 nil
	SyncedPct *float64 `json:"syncedPct,omitempty"`
}

// 软 RAID 在做什么
const (
	ArrayActive     = "active"
	ArrayInactive   = "inactive"
	ArrayRecovering = "recovering"
	ArrayResync     = "resync"
	ArrayCheck      = "check"
)

// StoragePool ZFS 的一个池
type StoragePool struct {
	Name  string `json:"name"`
	State string `json:"state"` // online、degraded、faulted、offline、removed、unavail、suspended
}

const (
	PoolOnline   = "online"
	PoolDegraded = "degraded" // 少了盘，数据还在
)

// MemoryErrors 内存纠错（ECC）从开机到现在
type MemoryErrors struct {
	Corrected   int64 `json:"corrected"`
	Uncorrected int64 `json:"uncorrected"` // 纠不回来的
}

// Syncing 正在重建、核对
func (a *SoftArray) Syncing() bool {
	return a.State != ArrayActive && a.State != ArrayInactive && a.State != ""
}

// Note 送来的一条是这块盘的哪一样；不认得的不管
func (d *DiskHealth) Note(name, state, attribute, unread string, value float64) {
	count := func(to **int64) { n := int64(value); *to = &n }
	switch name {
	case MetricDiskSize:
		d.SizeBytes = int64(value)
	case MetricDiskHealthNone:
		d.Unread = unread
	case MetricDiskHealthAt:
		at := time.Unix(int64(value), 0).UTC()
		d.ReadAt = &at
	case MetricHardwareStatus:
		d.State = state
	case MetricDiskEndurance: // 送来的是还剩多少
		used := roundTo(1-value, 4)
		d.EnduranceUsed = &used
	case MetricDiskWritten:
		d.WrittenBytes = &value
	case MetricDiskRead:
		d.ReadBytes = &value
	case MetricDiskTemperature:
		d.Celsius = &value
	case MetricDiskSMART:
		switch attribute {
		case SMARTReallocated:
			count(&d.Reallocated)
		case SMARTPending:
			count(&d.Pending)
		case SMARTUncorrectable, SMARTMediaErrors:
			count(&d.Uncorrectable)
		case SMARTPowerOnHours:
			count(&d.PowerOnHours)
		case SMARTSpare:
			d.SpareLeft = &value
		case SMARTSpareThreshold:
			d.SpareLimit = &value
		}
	}
}
