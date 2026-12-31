package diskhealth

// allowedCommands 会发给盘的全部命令。左边是 smart.go 里的名字，右边是它做什么：没有一个会写盘、改设置、启动自检。
// CHECK POWER MODE 由 power_linux.go 自己发：库要先发 IDENTIFY 才给问，有的盘会被它叫醒
var allowedCommands = map[string]string{
	"_SCSI_INQUIRY":           "是哪一种设备",
	"_SCSI_ATA_PASSTHRU_16":   "把下面的 ATA 命令带过去",
	"_ATA_IDENTIFY_DEVICE":    "型号、扇区多大、SMART 开没开",
	"_ATA_SMART":              "下面三种读法",
	"_SMART_READ_DATA":        "各项属性",
	"_SMART_READ_THRESHOLDS":  "各项属性低到多少算坏",
	"_SMART_READ_LOG":         "统计（写了多少、寿命用掉多少）",
	"nvmeAdminGetLogPage":     "下面那一页",
	"nvmeLogSmartInformation": "健康的那一页",
}
