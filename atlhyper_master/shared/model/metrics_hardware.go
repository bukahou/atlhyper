// metrics_hardware.go 硬件健康的判定结果
//
// 与 model/metrics 的上报模型分开：这里是「判定完的结果」，每格自带 status，
// 前端只渲染 chip 颜色，不再做任何阈值比较（大后端小前端）。
// 指针字段为 nil → JSON null → 前端显示「无数据」；绝不用零值冒充正常。
package model

import "AtlHyper/model/metrics"

// HardwareStatus 单格 / 节点的健康状态
type HardwareStatus string

const (
	HardwareGood HardwareStatus = "good"
	HardwareWarn HardwareStatus = "warn"
	HardwareCrit HardwareStatus = "crit"
	// HardwareUnknown 没有这个读数（节点没装传感器、或这一轮没采到）：⛔ 不能当成正常
	HardwareUnknown HardwareStatus = "unknown"
)

// HardwareTempCell 温度格（CPU / 磁盘 / 其他）
type HardwareTempCell struct {
	Value  float64        `json:"value"`
	Max    float64        `json:"max"`  // warn 阈值（传感器自带或画像表）
	Crit   float64        `json:"crit"` // crit 阈值
	Label  string         `json:"label,omitempty"`
	Status HardwareStatus `json:"status"`
}

// HardwareUndervoltCell 欠压格（树莓派）
type HardwareUndervoltCell struct {
	Alarm  bool           `json:"alarm"`
	Status HardwareStatus `json:"status"`
}

// HardwareFanCell 风扇格。RPM 为 nil = 没有转速传感器（只有 cooling state）。
type HardwareFanCell struct {
	RPM      *float64       `json:"rpm"`
	State    int            `json:"state"`
	MaxState int            `json:"maxState"`
	Status   HardwareStatus `json:"status"`
}

// HardwareFreqCell CPU 频率格（热降频判定）
type HardwareFreqCell struct {
	CurrentGHz float64        `json:"currentGHz"`
	MaxGHz     float64        `json:"maxGHz"`
	RatioPct   float64        `json:"ratioPct"`
	Status     HardwareStatus `json:"status"`
}

// HardwareAwaitCell 磁盘延迟格（该节点最差的块设备）
type HardwareAwaitCell struct {
	ValueMs float64        `json:"valueMs"`
	Device  string         `json:"device"`
	Status  HardwareStatus `json:"status"`
}

// HardwareUsageCell 资源使用率格（CPU / 内存 / 磁盘）。
// 硬件矩阵里排在温度之前 —— 四大件先看，硬件传感器随后。
type HardwareUsageCell struct {
	Value  float64        `json:"value"`
	Status HardwareStatus `json:"status"`
}

// HardwareSensorCell 单个温度传感器的判定结果（节点详情的温度卡用）。
// 与矩阵里的三个温度格不同：那三格是每类取最热的一个，这里是逐个列出。
type HardwareSensorCell struct {
	Label  string         `json:"label"`  // chip 可读名（coretemp / nvme0 / rp1_adc）
	Sensor string         `json:"sensor"` // temp1 / temp2 ...
	Class  string         `json:"class"`  // cpu / disk / other
	Value  float64        `json:"value"`
	Max    float64        `json:"max"`
	Crit   float64        `json:"crit"`
	Status HardwareStatus `json:"status"`
}

// HardwareRow 矩阵一行 = 一个节点
type HardwareRow struct {
	NodeName     string `json:"nodeName"`
	NodeIP       string `json:"nodeIP,omitempty"`
	Uptime       int64  `json:"uptime,omitempty"` // 秒
	Kernel       string `json:"kernel,omitempty"`
	Profile      string `json:"profile"`
	ProfileLabel string `json:"profileLabel"`
	// 四大件：CPU / 内存 / 磁盘 在前，温度及其余硬件传感器在后
	CPUUsage  *HardwareUsageCell     `json:"cpuUsage"`
	MemUsage  *HardwareUsageCell     `json:"memUsage"`
	DiskUsage *HardwareUsageCell     `json:"diskUsage"`
	CPUTemp   *HardwareTempCell      `json:"cpuTemp"`
	DiskTemp  *HardwareTempCell      `json:"diskTemp"`
	OtherTemp *HardwareTempCell      `json:"otherTemp"`
	Undervolt *HardwareUndervoltCell `json:"undervolt"`
	Fan       *HardwareFanCell       `json:"fan"`
	CPUFreq   *HardwareFreqCell      `json:"cpuFreq"`
	DiskAwait *HardwareAwaitCell     `json:"diskAwait"`
	// Sensors 全部温度传感器逐个判定，供节点详情的温度卡渲染；无传感器时为空数组
	Sensors []HardwareSensorCell `json:"sensors"`
	Overall HardwareStatus       `json:"overall"`
}

// HardwareMaxTemp 速览：集群最高温（含来源）
type HardwareMaxTemp struct {
	Value    float64        `json:"value"`
	NodeName string         `json:"nodeName"`
	Sensor   string         `json:"sensor"`
	Status   HardwareStatus `json:"status"`
}

// HardwareMaxAwait 速览：集群最差磁盘延迟
type HardwareMaxAwait struct {
	ValueMs  float64        `json:"valueMs"`
	NodeName string         `json:"nodeName"`
	Device   string         `json:"device"`
	Status   HardwareStatus `json:"status"`
}

// HardwareSummary 速览 tile 数据
type HardwareSummary struct {
	MaxTemp        *HardwareMaxTemp  `json:"maxTemp"`
	MaxDiskTemp    *HardwareMaxTemp  `json:"maxDiskTemp"`
	UndervoltNodes int               `json:"undervoltNodes"`
	ThrottledNodes int               `json:"throttledNodes"`
	MaxDiskAwait   *HardwareMaxAwait `json:"maxDiskAwait"`
	// WarningNodes 整行结论（overall）为 warn / crit 的节点数
	WarningNodes int `json:"warningNodes"`
}

// HardwareHealthResponse 完整响应 data
type HardwareHealthResponse struct {
	Rows    []HardwareRow   `json:"rows"`
	Summary HardwareSummary `json:"summary"`
	// Issues 要注意的硬件项（crit 在前，其余按节点顺序）；基础设施页的「硬件健康」直接列它
	Issues []HardwareIssue `json:"issues"`
	// Checks 一共判定了多少项硬件（各节点有读数的硬件格之和）
	Checks int `json:"checks"`
	// Machines 不在 K8s 里的机器的，单独列：上面几项只说集群的节点
	Machines HardwareFindings `json:"machines"`
}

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
	Value    *float64       `json:"value"`  // 没有数值的项（如欠压）为 null
	Unit     string         `json:"unit"`   // ms / celsius / rpm / percent；没有数值时为空串
	Device   string         `json:"device"` // 磁盘设备名或传感器名；没有时为空串
	// AboveOthers 温度：比别的节点同一种部件（中间那个）高多少度；不高、没有别的节点可比、不是温度时为 null
	AboveOthers *float64 `json:"aboveOthers"`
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

// ──────────────────────────────────────────────────────────────
// 节点的读数与节点详情（GET /api/v2/observe/metrics/nodes/{name}）
// ──────────────────────────────────────────────────────────────
//
// 与硬件矩阵的区别：矩阵只看硬件传感器，这里是每台节点各项读数（四大资源、压力、系统）的值与等级。

// NodeDiskLevels 单块盘各读数的等级
type NodeDiskLevels struct {
	Usage  HardwareStatus `json:"usage"` // 容量：这一行所在的那块盘的等级（NodeVolume）；inode 单独一项，矩阵里的磁盘格取两者更满的一个
	Inode  HardwareStatus `json:"inode"`
	IOUtil HardwareStatus `json:"ioUtil"`
}

// NodePSILevels 压力失速（some / full）各项的等级
type NodePSILevels struct {
	CPUSome HardwareStatus `json:"cpuSome"`
	MemSome HardwareStatus `json:"memSome"`
	MemFull HardwareStatus `json:"memFull"`
	IOSome  HardwareStatus `json:"ioSome"`
	IOFull  HardwareStatus `json:"ioFull"`
}

// NodeVMStatLevels 换页与缺页的等级
type NodeVMStatLevels struct {
	MajorFaults HardwareStatus `json:"majorFaults"`
	SwapIn      HardwareStatus `json:"swapIn"`
	SwapOut     HardwareStatus `json:"swapOut"`
}

// NodeLevels 节点详情各读数的等级（后端判定，前端只按它上色）。
// 读数所在的采集项没采到时为 unknown。整台节点的结论看硬件矩阵那一行的 overall。
type NodeLevels struct {
	CPU          HardwareStatus   `json:"cpu"`
	CPULoad      HardwareStatus   `json:"cpuLoad"` // 每核负载（排队等 CPU）
	IOWait       HardwareStatus   `json:"iowait"`
	Memory       HardwareStatus   `json:"memory"`
	Swap         HardwareStatus   `json:"swap"`
	OOMKill      HardwareStatus   `json:"oomKill"`
	Disks        []NodeDiskLevels `json:"disks"` // 与节点的 disks 一一对应
	PSI          NodePSILevels    `json:"psi"`
	VMStat       NodeVMStatLevels `json:"vmstat"`
	FileFD       HardwareStatus   `json:"fileFd"`
	Conntrack    HardwareStatus   `json:"conntrack"`
	ProcsBlocked HardwareStatus   `json:"procsBlocked"`
	TimeSync     HardwareStatus   `json:"timeSync"`
	Entropy      HardwareStatus   `json:"entropy"`
}

// NodeMetricsView 节点指标 + 派生值 + 等级。
// 内嵌上报的原始结构，原有字段在 JSON 里保持不变。
type NodeMetricsView struct {
	metrics.NodeMetrics
	// PrimaryDiskIndex 主磁盘在 disks 里的下标（规则在 model/metrics），没有为 null
	PrimaryDiskIndex *int `json:"primaryDiskIndex"`
	// Volumes 各块盘：同一个分区挂在几处只算一块，网络盘不算；系统盘在前
	Volumes []NodeVolume `json:"volumes"`
	// NamedVolume 系统盘之外要注意的那块盘在 volumes 里的下标（几块时是最要紧的），都没有事为 null：节点表、首页点名写它
	NamedVolume *int `json:"namedVolume"`
	// Health 每块盘自己记着的健康、软 RAID、ZFS、内存纠错（盖住读数里原样的那一份）
	Health HostHealth `json:"health"`
	// CPULoadPerCore 1 分钟负载 ÷ 核数（跨机型可比）；取不到核数为 null
	CPULoadPerCore *float64 `json:"cpuLoadPerCore"`
	// FileFDUsagePct 文件句柄占用率；内核不设上限或取不到上限时为 null
	FileFDUsagePct *float64 `json:"fileFdUsagePct"`
	// ConntrackUsagePct 连接跟踪表占用率；取不到上限时为 null
	ConntrackUsagePct *float64   `json:"conntrackUsagePct"`
	Levels            NodeLevels `json:"levels"`

	// 以下是基础设施节点表要的（从 K8s 快照与时序补）
	Role         string      `json:"role"`         // control-plane / worker；K8s 里没有这个节点时为空
	Pods         int         `json:"pods"`         // 这个节点上还没结束的 Pod
	FinishedPods int         `json:"finishedPods"` // 这个节点上已结束的 Pod（Succeeded / Failed，K8s 还没清掉）
	Status       ViewStatus  `json:"status"`       // code：NodeStatus*
	NIC          NodeNICView `json:"nic"`          // 物理网卡最近断过没有
}

// 节点状态代码
const (
	NodeStatusMemoryTight = "memory_tight"
	NodeStatusDisk        = "disk"
	NodeStatusConntrack   = "conntrack"      // 连接跟踪表快满了
	NodeStatusClock       = "clock_unsynced" // 系统时钟没有在对时
	NodeStatusOK          = "ok"
	NodeStatusOffline     = "offline" // K8s 说它不在线，这一轮也没有读数
	NodeStatusUnknown     = "unknown" // 内存与主磁盘都没有读数：⛔ 不当成正常
)

// NodeDetailView 单个节点（GET /api/v2/observe/metrics/nodes/{name}）：节点表那一行的全部内容 + 硬件与系统
type NodeDetailView struct {
	Node   NodeMetricsView `json:"node"`
	System NodeSystemInfo  `json:"system"`
	Gauges NodeGauges      `json:"gauges"`
	// Baselines 节点各张图对应的引擎基线学了多少（只列有基线的图）；引擎没装或还没有基线时为空数组
	Baselines []NodeChartBaseline `json:"baselines"`
}

// NodeChartBaseline 节点详情一张图对应的引擎基线的学习进度：前 LearnAfter 个点只学平时的样子、不做统计判断
// （超过硬线的照样判，见冷启动的硬线）
type NodeChartBaseline struct {
	// Chart 节点详情的图，键与节点历史曲线同一套
	Chart NodeChart `json:"chart"`
	// Metric 引擎的指标名
	Metric     string `json:"metric"`
	Learning   bool   `json:"learning"`
	Samples    int64  `json:"samples"`
	LearnAfter int    `json:"learnAfter"`
}

// NodeSystemInfo 节点的硬件与系统（来自 K8s 的节点信息与节点指标；取不到的为空串 / 0，前端显示「—」）
type NodeSystemInfo struct {
	CPUCores      float64 `json:"cpuCores"`
	Arch          string  `json:"arch"`
	MemoryBytes   int64   `json:"memoryBytes"`
	OS            string  `json:"os"`
	Kernel        string  `json:"kernel"`
	Kubelet       string  `json:"kubelet"`
	UptimeSeconds int64   `json:"uptimeSeconds"`
	Schedulable   bool    `json:"schedulable"` // 能不能接新 Pod（没被封锁）
}

// NodeChart 节点详情的图（键与节点历史曲线同一套）
type NodeChart string

// 有引擎基线的节点图
const (
	NodeChartCPU         NodeChart = "cpu"
	NodeChartMemory      NodeChart = "memory"
	NodeChartMemPressure NodeChart = "memPressure"
	NodeChartDisk        NodeChart = "disk"
)
