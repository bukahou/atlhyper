// Package metrics 定义基础设施指标数据模型
//
// 数据源: ClickHouse otel_metrics_gauge + otel_metrics_sum (Node Exporter)
package metrics

import (
	"strings"
	"time"
)

// ============================================================
// NodeMetrics — 节点指标快照（某时刻）
// ============================================================

// NodeMetrics 单个节点的指标快照（从 ClickHouse 查询聚合）
type NodeMetrics struct {
	NodeName  string    `json:"nodeName"`
	NodeIP    string    `json:"nodeIP"`
	Timestamp time.Time `json:"timestamp"`

	CPU         NodeCPU         `json:"cpu"`
	Memory      NodeMemory      `json:"memory"`
	Disks       []NodeDisk      `json:"disks"`
	Networks    []NodeNetwork   `json:"networks"`
	Temperature NodeTemperature `json:"temperature"`

	PSI     NodePSI     `json:"psi"`
	TCP     NodeTCP     `json:"tcp"`
	System  NodeSystem  `json:"system"`
	VMStat  NodeVMStat  `json:"vmstat"`
	Softnet NodeSoftnet `json:"softnet"`

	Kernel string `json:"kernel,omitempty"`
	Uptime int64  `json:"uptime,omitempty"`
	// OS 是哪个系统（如 Ubuntu 24.04.1 LTS）；只有不在 K8s 里的机器带，节点的看 K8s 报的
	OS string `json:"os,omitempty"`

	// AgentMemoryBytes 那台机器上的 Agent 自己用着多少内存；只有不在 K8s 里的机器带，旧版 Agent、旧版 Station 没有（为 0）
	AgentMemoryBytes int64 `json:"agentMemoryBytes,omitempty"`

	// 硬件健康（Phase 1a）。Hardware 为 nil 表示上报方（旧版 Agent）不采集，
	// Master 判定时按「无数据」处理，不得视为正常。
	HardwareProfile HardwareProfile `json:"hardwareProfile,omitempty"`
	Hardware        *NodeHardware   `json:"hardware,omitempty"`

	// Health 盘的健康、软 RAID、ZFS、内存纠错；旧版 Station 不带（nil）
	Health *HostHealth `json:"health,omitempty"`

	// Unavailable 列出本次采集中查询失败的 section（取值见 Section* 常量）。
	//
	// 背景（2026-08-29 压测缺陷 ①，同类事故 2026-08-24 已发生过）：
	// 采集查询失败曾被静默吞掉，结构体保持零值，前端把 0 当真实测量
	// 渲染成「CPU 0.0%」—— 观测系统在自己失效时假装正常。
	// 消费方（Master convert / 前端）遇到列出的 section 必须按
	// 「无数据」处理（nil 格子 / 灰色占位），不得当作零值渲染。
	Unavailable []string `json:"unavailable,omitempty"`

	// Pending 还没有数的几类（取值见 Section* 常量）：里面靠两次采样算出来的（用量占比、每秒多少）还算不出，
	// 刚装好、刚接上的头一分钟就是这样。那几个字段是零值，⛔ 不当真的 0；同一类里的瞬时值（负载、磁盘占用）照常。
	// 旧版 Station 不带
	Pending []string `json:"pending,omitempty"`

	// Platform 不是 Linux 的写是什么系统（machine.SystemMac）：那台机器上的 Agent 自己报的，由主控填。
	// 上面有几样是 Linux 才有的（校时、熵、换页……），别的系统上是零值，⛔ 不当真的 0
	Platform string `json:"-"`
}

// OnLinux 是 Linux 的：没有说是什么系统的都是
func (m *NodeMetrics) OnLinux() bool { return m.Platform == "" }

// 采集 section 键 —— Agent 声明失败与 Master 判定共用，禁止散写字符串。
// （契约层纪律：底层替换致静默失效已发生三次，查询只认统一名）
const (
	SectionCPU         = "cpu"         // fillCPU：使用率 / 负载 / 核数 / 频率
	SectionMemory      = "memory"      // fillScalarGauges：内存
	SectionTCP         = "tcp"         // fillScalarGauges：TCP 连接
	SectionSystem      = "system"      // fillScalarGauges：文件句柄 / 熵 / 进程
	SectionDisks       = "disks"       // fillDisks：磁盘用量与 IO
	SectionNetworks    = "networks"    // fillNetworks：网卡流量
	SectionTemperature = "temperature" // fillTemperature：hwmon 温度
	SectionHardware    = "hardware"    // fillHardware：风扇 / 欠压 / 散热
	SectionPSI         = "psi"         // fillPSI：压力失速
	SectionVMStat      = "vmstat"      // fillVMStat：缺页 / 换页 / softnet
	SectionSystemInfo  = "systeminfo"  // fillSystemInfo：内核 / 开机时间
)

type NodeCPU struct {
	UsagePct  float64   `json:"usagePct"`
	UserPct   float64   `json:"userPct"`
	SystemPct float64   `json:"systemPct"`
	IOWaitPct float64   `json:"iowaitPct"`
	Load1     float64   `json:"load1"`
	Load5     float64   `json:"load5"`
	Load15    float64   `json:"load15"`
	Cores     int       `json:"cores"`
	FreqHz    []float64 `json:"freqHz,omitempty"`    // 各核当前频率（node_cpu_scaling_frequency_hertz）
	FreqMaxHz float64   `json:"freqMaxHz,omitempty"` // 标称最高频率（node_cpu_scaling_frequency_max_hertz）
}

// CPUOtherPct 用了的里面，除了程序（user）、系统（system）、等磁盘（iowait）还有多少：低优先级的程序、中断、被宿主机拿走的
func CPUOtherPct(used, user, system, iowait float64) float64 {
	return roundTo(max(used-user-system-iowait, 0), 2)
}

type NodeMemory struct {
	TotalBytes     int64   `json:"totalBytes"`
	AvailableBytes int64   `json:"availableBytes"`
	FreeBytes      int64   `json:"freeBytes"`
	CachedBytes    int64   `json:"cachedBytes"`
	BuffersBytes   int64   `json:"buffersBytes"`
	UsagePct       float64 `json:"usagePct"`
	SwapTotalBytes int64   `json:"swapTotalBytes"`
	SwapFreeBytes  int64   `json:"swapFreeBytes"`
	SwapUsagePct   float64 `json:"swapUsagePct"`
	// OOMKillTotal 内核 OOM 杀进程的累计次数。USE 里内存的「错误」项 ——
	// 使用率回落后现场就没了，只有这个计数留得住痕迹。
	OOMKillTotal int64 `json:"oomKillTotal"`
	// OOMKillsRecent 最近 24 小时里新增的；没有采样、没查到、旧版 Station 为 nil（不知道，⛔ 不当成没有）
	OOMKillsRecent *OOMKills `json:"oomKillsRecent,omitempty"`
}

type NodeDisk struct {
	Device           string  `json:"device"`
	MountPoint       string  `json:"mountPoint"`
	FSType           string  `json:"fsType"`
	TotalBytes       int64   `json:"totalBytes"`
	AvailBytes       int64   `json:"availBytes"`
	UsagePct         float64 `json:"usagePct"`
	ReadBytesPerSec  float64 `json:"readBytesPerSec"`
	WriteBytesPerSec float64 `json:"writeBytesPerSec"`
	ReadIOPS         float64 `json:"readIOPS"`
	WriteIOPS        float64 `json:"writeIOPS"`
	IOUtilPct        float64 `json:"ioUtilPct"`
	AwaitReadMs      float64 `json:"awaitReadMs"`   // 平均读延迟 = read_time 速率 ÷ reads_completed 速率
	AwaitWriteMs     float64 `json:"awaitWriteMs"`  // 平均写延迟
	QueueDepth       float64 `json:"queueDepth"`    // 平均在途请求数 = io_time_weighted 速率
	InodeUsagePct    float64 `json:"inodeUsagePct"` // inode 用尽同样会让写入失败，且容量还很空
	ReadOnly         bool    `json:"readOnly"`      // 文件系统被内核改判只读 = 盘出错的强信号
	// IOUnknown 对不上读写计数（只写着 /dev/root，又认不出是哪块盘）：上面的几个读写数都是 0，不是真的 0
	IOUnknown bool `json:"ioUnknown,omitempty"`
	// Flush 刷写；nil = 没有这项数据（采集器没采、内核太旧、旧版 Agent）
	Flush *DiskFlush `json:"flush,omitempty"`
}

type NodeNetwork struct {
	Interface     string  `json:"interface"`
	Up            bool    `json:"up"`
	SpeedBps      int64   `json:"speedBps"`
	MTU           int     `json:"mtu"`
	RxBytesPerSec float64 `json:"rxBytesPerSec"`
	TxBytesPerSec float64 `json:"txBytesPerSec"`
	RxPktPerSec   float64 `json:"rxPktPerSec"`
	TxPktPerSec   float64 `json:"txPktPerSec"`
	RxErrPerSec   float64 `json:"rxErrPerSec"`
	TxErrPerSec   float64 `json:"txErrPerSec"`
	RxDropPerSec  float64 `json:"rxDropPerSec"`
	TxDropPerSec  float64 `json:"txDropPerSec"`
	// Carrier 最近一段时间断过几次；nil = 不知道（见 NetworkCarrier），虚拟接口不给
	Carrier *NetworkCarrier `json:"carrier,omitempty"`
}

type NodeTemperature struct {
	CPUTempC float64      `json:"cpuTempC"`
	CPUMaxC  float64      `json:"cpuMaxC"`
	CPUCritC float64      `json:"cpuCritC"`
	Sensors  []TempSensor `json:"sensors"`
}

type TempSensor struct {
	Chip     string  `json:"chip"`
	ChipName string  `json:"chipName,omitempty"` // node_hwmon_chip_names 的可读名（coretemp / nvme / rp1_adc ...）
	Sensor   string  `json:"sensor"`
	Label    string  `json:"label,omitempty"` // 探头自己标的名字（node_hwmon_sensor_label，如 CPU Temperature）；没标为空
	CurrentC float64 `json:"currentC"`
	MaxC     float64 `json:"maxC"`
	CritC    float64 `json:"critC"`
	// AvgC 最近十分钟的平均，判高不高用它；采样太少、旧版 Station 为 nil（不判）
	AvgC *float64 `json:"avgC,omitempty"`
}

type NodePSI struct {
	CPUSomePct float64 `json:"cpuSomePct"`
	MemSomePct float64 `json:"memSomePct"`
	MemFullPct float64 `json:"memFullPct"`
	IOSomePct  float64 `json:"ioSomePct"`
	IOFullPct  float64 `json:"ioFullPct"`
}

type NodeTCP struct {
	CurrEstab   int64 `json:"currEstab"`
	Alloc       int64 `json:"alloc"`
	InUse       int64 `json:"inUse"`
	TimeWait    int64 `json:"timeWait"`
	SocketsUsed int64 `json:"socketsUsed"`
}

type NodeSystem struct {
	ConntrackEntries int64 `json:"conntrackEntries"`
	ConntrackLimit   int64 `json:"conntrackLimit"`
	FilefdAllocated  int64 `json:"filefdAllocated"`
	FilefdMax        int64 `json:"filefdMax"`
	// FilefdUnlimited: 内核 fs.file-max 为 2^63-1（现代内核默认，即无限制）。
	// 语义判定在采集侧完成，前端据此渲染「无限制」而非天文数字。
	FilefdUnlimited bool  `json:"filefdUnlimited,omitempty"`
	EntropyBits     int64 `json:"entropyBits"`
	// ProcsRunning / ProcsBlocked 运行队列与 D 状态进程数：
	// Blocked 持续大于 0 说明进程卡在不可中断 IO 上，是磁盘故障的早期信号
	ProcsRunning int64 `json:"procsRunning"`
	ProcsBlocked int64 `json:"procsBlocked"`
	ArpEntries   int64 `json:"arpEntries"`
	// TimeOffsetMs / TimeSynced NTP 校时状态。时钟漂移会让日志与 trace 的时间线对不上
	TimeOffsetMs float64 `json:"timeOffsetMs"`
	TimeSynced   bool    `json:"timeSynced"`
	// TimeSyncKnown 读到了对时状态；没读到时 TimeSynced 为 false 不等于没在对时
	TimeSyncKnown bool `json:"timeSyncKnown"`
}

type NodeVMStat struct {
	PgFaultPerSec    float64 `json:"pgFaultPerSec"`
	PgMajFaultPerSec float64 `json:"pgMajFaultPerSec"`
	PswpInPerSec     float64 `json:"pswpInPerSec"`
	PswpOutPerSec    float64 `json:"pswpOutPerSec"`
}

type NodeSoftnet struct {
	DroppedPerSec  float64 `json:"droppedPerSec"`
	SqueezedPerSec float64 `json:"squeezedPerSec"`
}

// ============================================================
// 时序数据（趋势图用）
// ============================================================

type Point struct {
	Timestamp time.Time `json:"timestamp"`
	Value     float64   `json:"value"`
}

// Summary 集群节点指标概览
type Summary struct {
	TotalNodes  int     `json:"totalNodes"`
	OnlineNodes int     `json:"onlineNodes"`
	AvgCPUPct   float64 `json:"avgCpuPct"`
	AvgMemPct   float64 `json:"avgMemPct"`
	MaxCPUPct   float64 `json:"maxCpuPct"`
	MaxMemPct   float64 `json:"maxMemPct"`
	MaxCPUTemp  float64 `json:"maxCpuTemp"`
}

// ============================================================
// 辅助方法
// ============================================================

// PrimaryDiskIndex 主磁盘在 Disks 里的下标；没有可用的盘返回 -1。
//
// 主磁盘 = 根分区；没有根分区时取容量最大的已挂载分区。
// 不取「最满的分区」：/boot/firmware 只有 512MB，用掉 37% 毫无意义，却会盖住真正的根分区。
// 没有挂载点的块设备没有用量可言，网络盘不是这台机器的，都不参与。全项目（Agent 的趋势点、Master 的判定、前端排序）只认这一份。
func (m *NodeMetrics) PrimaryDiskIndex() int {
	primary := -1
	for i := range m.Disks {
		d := &m.Disks[i]
		if d.MountPoint == "/" {
			return i
		}
		if d.Local() && (primary < 0 || d.TotalBytes > m.Disks[primary].TotalBytes) {
			primary = i
		}
	}
	return primary
}

// GetPrimaryDisk 主磁盘（规则见 PrimaryDiskIndex）；没有返回 nil
func (m *NodeMetrics) GetPrimaryDisk() *NodeDisk {
	if i := m.PrimaryDiskIndex(); i >= 0 {
		return &m.Disks[i]
	}
	return nil
}

// DeviceMapperVolume 这块盘是 device-mapper 卷（LVM 等）：文件系统一侧叫 /dev/mapper/<卷名>，读写计数一侧叫 dm-N，
// 两边的名字推不出对应关系，读写取不到
func (d *NodeDisk) DeviceMapperVolume() bool {
	dev := strings.TrimPrefix(d.Device, "/dev/")
	return strings.HasPrefix(dev, "mapper/") || strings.HasPrefix(dev, "dm-")
}

// MostMemoryUsed 内存用得最多的节点下标（总览「最吃紧的节点」与 AI 的节点工具同一个取法：同为最大时取前面的）；没有节点为 -1
func MostMemoryUsed(nodes []NodeMetrics) int {
	best := -1
	for i := range nodes {
		if best < 0 || nodes[i].Memory.UsagePct > nodes[best].Memory.UsagePct {
			best = i
		}
	}
	return best
}
