package metrics

import "time"

// 每块盘的健康。名字照 OpenTelemetry 的硬件约定（hw.*），约定里没有的才自己起。
// ⛔ 约定里推荐的 hw.serial_number 不送：认得出是谁的盘
const (
	MetricDiskEndurance   = "hw.physical_disk.endurance_utilization" // 寿命还剩几分之几；过了厂家说的会是负的
	MetricDiskSize        = "hw.physical_disk.size"                  // 字节
	MetricDiskSMART       = "hw.physical_disk.smart"                 // 盘自己记着的一项，哪一项看 AttrSMARTAttribute
	MetricHardwareStatus  = "hw.status"                              // 值是 1，怎样看 AttrHardwareState
	MetricDiskTemperature = "hw.temperature"                         // 摄氏度
	MetricDiskWritten     = "atlhyper.disk.lifetime_written"         // 出厂以来写了多少字节。约定里没有
	MetricDiskRead        = "atlhyper.disk.lifetime_read"
	MetricDiskHealthAt    = "atlhyper.disk.health_read_at" // 上面这些是哪一刻读的（Unix 秒）：在睡的盘沿用上一次的
	MetricDiskHealthNone  = "atlhyper.disk.health_unread"  // 值是 1：这块盘读不到，为什么看 AttrDiskUnread

	// MetricDiskReaderMissing 值是 1：这台上没有读盘的那个小程序，或它很久没有写了。有了它，没有装与 Agent 旧才分得开
	MetricDiskReaderMissing = "atlhyper.disk.reader_missing"

	AttrHardwareID     = "hw.id" // 内核给的名字：sda、nvme0n1，与读写、空间的指标里的 device 同一个
	AttrHardwareType   = "hw.type"
	AttrHardwareModel  = "hw.model"
	AttrHardwareState  = "hw.state"
	AttrDiskType       = "hw.physical_disk.type"  // hdd、ssd、nvme
	AttrDiskState      = "hw.physical_disk.state" // 约定里现成的只有 remaining
	AttrSMARTAttribute = "hw.physical_disk.smart_attribute"
	AttrDiskUnread     = "atlhyper.disk.unread_reason"
	AttrReaderMissing  = "atlhyper.disk.reader_missing_reason"

	HardwarePhysicalDisk    = "physical_disk"
	DiskRemaining           = "remaining"
	HardwareOK              = "ok"
	HardwarePredictedToFail = "predicted_failure"
	HardwareFailed          = "failed"

	SMARTReallocated    = "Reallocated_Sector_Ct" // 三个名字照 smartmontools
	SMARTPending        = "Current_Pending_Sector"
	SMARTUncorrectable  = "Offline_Uncorrectable"
	SMARTMediaErrors    = "Media_Errors" // 三个名字照 NVMe 规范
	SMARTSpare          = "Available_Spare"
	SMARTSpareThreshold = "Available_Spare_Threshold"
	SMARTPowerOnHours   = "Power_On_Hours"

	DiskReaderNotInstalled = "not_installed"
	DiskReaderStopped      = "stopped"
)

const (
	DiskHealthEvery     = 10 * time.Minute // 没有变也隔这么久再送一次：查询只看最近一段
	DiskReaderSilentFor = 3 * time.Hour    // 每小时该写一次，这么久没有写就是停了
)

// DiskHealthMetrics 盘的健康的那几个
func DiskHealthMetrics() []string {
	return []string{MetricDiskEndurance, MetricDiskSize, MetricDiskSMART, MetricHardwareStatus, MetricDiskTemperature,
		MetricDiskWritten, MetricDiskRead, MetricDiskHealthAt, MetricDiskHealthNone, MetricDiskReaderMissing}
}
