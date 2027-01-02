package model

// HardwareFindings 一批机器的硬件：判定了多少项、要注意的是哪几项（nodeName 是机器的名字）
type HardwareFindings struct {
	Checks int             `json:"checks"`
	Issues []HardwareIssue `json:"issues"`
}

// HardwareIssue 一处要注意的硬件
type HardwareIssue struct {
	NodeName string         `json:"nodeName"`
	Part     string         `json:"part"` // HardwarePart*
	Status   HardwareStatus `json:"status"`
	Value    *float64       `json:"value"`  // 没有数值的项（如欠压）为 null；温度是最近十分钟的平均
	Unit     string         `json:"unit"`   // ms / celsius / rpm / percent；没有数值时为空串
	Device   string         `json:"device"` // 磁盘设备名或传感器名；没有时为空串
	// Probe 温度：探头自己标的名字；没标、不是温度时为空串
	Probe string `json:"probe"`
	// AboveOthers 温度：比别的节点上同一种探头（中间那个）高多少度；不高、可比的节点不够、不是温度时为 null
	AboveOthers *float64 `json:"aboveOthers"`
	// CPUTempC 不是 CPU 自带的探头偏高时，CPU 自带的那个同一段时间的平均；没有、不是这种情况时为 null
	CPUTempC *float64 `json:"cpuTempC"`
}

// 硬件部件（顺序即同一节点里谁先说）
const (
	HardwarePartDiskAwait = "disk_await"
	HardwarePartCPUTemp   = "cpu_temp"
	HardwarePartDiskTemp  = "disk_temp"
	HardwarePartOtherTemp = "other_temp"
	HardwarePartUndervolt = "undervolt"
	HardwarePartFan       = "fan"
	HardwarePartCPUFreq   = "cpu_freq"
)
