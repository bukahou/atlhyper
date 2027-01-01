// atlhyper_master_v2/model/capacity_forecast.go
// 容量：什么东西多久会用完（PVC、节点、集群的预测）

package model

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 预测对象的种类
const (
	CapacityKindVolume     = "volume"      // 一个 PVC
	CapacityKindNodeMemory = "node_memory" // 一个节点的内存
	CapacityKindNodeDisk   = "node_disk"   // 一个节点的系统盘（主磁盘一项；/var、kubelet、容器运行时单独一个分区的也各一项）
	// CapacityKindMachineDisk 一台不在 K8s 里的机器的系统盘；按写满算，没有 kubelet 的驱逐线
	CapacityKindMachineDisk = "machine_disk"
	// CapacityKindNodeDataDisk、CapacityKindMachineDataDisk 一个节点、一台机器的数据盘，一块一项；按写满算，要不要注意见 DataDiskLevel
	CapacityKindNodeDataDisk    = "node_data_disk"
	CapacityKindMachineDataDisk = "machine_data_disk"
	CapacityKindPodSlots        = "pod_slots" // 整个集群按内存申请量还能放多少
)

// 多久用完的几种情况
const (
	CapacityEtaDays         = "days"              // 照现在的涨法若干天后满
	CapacityEtaNever        = "never"             // 不涨或在降
	CapacityEtaInsufficient = "insufficient_data" // 数据不到 MinDays 天，不预测
	CapacityEtaAlready      = "already"           // 已经满了
	// CapacityEtaAfterJump 最后一天刚跳上去、之后还没有数据：看不出是一次性的还是开始持续地涨，先不估
	CapacityEtaAfterJump = "after_jump"
)

// 「现在用了多少」的出处（CapacityForecast.NowSource）
const (
	CapacityNowLive     = "live"      // 实时读数：节点的与节点页同一个（指标快照），存储卷取 kubelet 统计，集群申请量取 K8s 快照
	CapacityNowDailyMax = "daily_max" // 没有实时读数：最近一次计算时当天的最大值
)

// CapacitySubject 预测的是谁：PVC 是命名空间 + 名字，节点只有名字，集群两个都是空串
type CapacitySubject struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// CapacityEta 多久用完。日期都是 UTC 的日历日（YYYY-MM-DD）
type CapacityEta struct {
	State string   `json:"state"`
	Days  *float64 `json:"days"` // state = days 时的中间估计，其余为 null
	// Earliest / Latest 80% 可能的范围里最早、最晚满的日期；Latest 为空串表示范围的下沿不涨（可能不会满）
	Earliest string `json:"earliest"`
	Latest   string `json:"latest"`
}

// CapacityForecast 列表里的一行
type CapacityForecast struct {
	Key     string          `json:"key"`
	Kind    string          `json:"kind"`
	Subject CapacitySubject `json:"subject"`
	// Mount 节点、机器的盘的挂载点；其余种类为空串
	Mount string `json:"mount"`
	// DiskVolumes 这块盘上的卷（「命名空间/名字」），K8s 给它们报的是整块盘的用量，不单独列；没有时不带
	DiskVolumes   []string `json:"diskVolumes,omitempty"`
	CapacityBytes int64    `json:"capacityBytes"` // 卷的容量 / 节点的内存或系统盘 / 集群可分配的内存
	UsedBytes     int64    `json:"usedBytes"`     // 现在用了（或申请了）多少
	NowPct        float64  `json:"nowPct"`
	// FullPct 用到多少算满（预测与图上的满线都按它）：节点系统盘是 CapacityParams.DiskFullPct，其余 100
	FullPct float64 `json:"fullPct"`
	// NowSource 「现在」（nowPct、usedBytes）的出处：live / daily_max
	NowSource string `json:"nowSource"`
	// WeeklyGrowthPct 每周涨几个百分点（不含一次性的跳变）；数据不够、刚跳上去时为 null
	WeeklyGrowthPct *float64    `json:"weeklyGrowthPct"`
	Days            int         `json:"days"` // 有几天的数据（每天一个最大值）
	Eta             CapacityEta `json:"eta"`
	Tone            string      `json:"tone"` // "" / warn / crit
	// Jumps 一次性的跳变（不算进涨速），从早到晚；没有为空数组
	Jumps []CapacityJump `json:"jumps"`
}

// CapacityJump 一次性的跳变
type CapacityJump struct {
	// Day 跳到的那一天（UTC 的日历日）：这一天的最大值比前一天差了 DeltaPct；Live 时是今天（今天的最大值之后到现在）
	Day      string  `json:"day"`
	DeltaPct float64 `json:"deltaPct"` // 百分点，正数是涨、负数是降
	// Live 是现在的实时读数比今天的最大值差了这么多（今天之内降下来了），不是两天之间
	Live bool `json:"live"`
}

// CapacityPoint 一天的最大用量
type CapacityPoint struct {
	Day   string  `json:"day"`
	Value float64 `json:"value"`
}

// CapacityProjectionPoint 往后推的一天：中间估计与 80% 可能的范围
type CapacityProjectionPoint struct {
	Day   string  `json:"day"`
	Value float64 `json:"value"`
	Low   float64 `json:"low"`
	High  float64 `json:"high"`
}

// CapacityForecastDetail GET /capacity/forecasts/{key}
type CapacityForecastDetail struct {
	Item       CapacityForecast          `json:"item"`
	History    []CapacityPoint           `json:"history"`
	Projection []CapacityProjectionPoint `json:"projection"`
	FullAt     string                    `json:"fullAt"` // 中间估计满的日期；不会满或数据不够为空串
	AlertLine  float64                   `json:"alertLine"`
	ComputedAt string                    `json:"computedAt"`
	// Earlier History 之前的每天最大值：只给人看，预测不用。存储卷、集群申请量没有，不带
	Earlier *CapacityEarlier `json:"earlier,omitempty"`
}

// CapacityEarlier 更早的每天最大值（主控存着的，最多一年）。按 1 分钟的读数取最高，History 按 5 分钟的平均取，接上的地方会略高一点
type CapacityEarlier struct {
	Points []CapacityPoint `json:"points"`
	// DataFrom 从哪一刻开始存着；一点都没有时为 null
	DataFrom *time.Time `json:"dataFrom"`
	Unread   bool       `json:"unread"` // 这一次没读出来（不是没有）
}

// CapacityFirst 最先用完的那一项
type CapacityFirst struct {
	Key  string  `json:"key"`
	Days float64 `json:"days"`
}

// FirstToRunOut 排好序（先满的在前）的预测里最先用完的那一项：已经满的，或按天数会满的第一项；都不会满为 nil
func FirstToRunOut(items []CapacityForecast) *CapacityFirst {
	for _, it := range items {
		if it.Eta.State == CapacityEtaAlready {
			return &CapacityFirst{Key: it.Key}
		}
		if it.Eta.State == CapacityEtaDays && it.Eta.Days != nil {
			return &CapacityFirst{Key: it.Key, Days: *it.Eta.Days}
		}
	}
	return nil
}

// CapacityForecastList GET /capacity/forecasts
type CapacityForecastList struct {
	Items      []CapacityForecast `json:"items"`
	Summary    CapacitySummary    `json:"summary"`
	ComputedAt string             `json:"computedAt"` // 最近一次算的时刻；还没算过为空串
	// DataDays 各项里最长有几天每天的最大值（预测最多看 Params.HistoryDays 天）；还没算过为 0
	DataDays int            `json:"dataDays"`
	Params   CapacityParams `json:"params"`
	// NearLimit 内存一直贴着上限的容器：现在的，不是几小时算一次的
	NearLimit CapacityNearLimit `json:"nearLimit"`
}

// CapacityNearLimitShown 贴着上限的容器最多列几个，其余只给一共几个
const CapacityNearLimitShown = 10

// CapacityNearLimit 内存一直贴着上限的容器：用到上限的 Percent% 以上、已经 Hours 个小时以上
type CapacityNearLimit struct {
	Items   []aiops.MemoryNearLimit `json:"items"` // 最要紧的在前：还在涨的、离上限近的
	Total   int                     `json:"total"`
	Percent int                     `json:"percent"`
	Hours   int                     `json:"hours"`
}
