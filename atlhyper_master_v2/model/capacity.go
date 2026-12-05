// atlhyper_master_v2/model/capacity.go
// 容量（S6）：什么东西多久会用完；申请的资源和实际用的差多少
package model

import "errors"

// 预测对象的种类
const (
	CapacityKindVolume     = "volume"      // 一个 PVC
	CapacityKindNodeMemory = "node_memory" // 一个节点的内存
	CapacityKindNodeDisk   = "node_disk"   // 一个节点的系统盘（主磁盘：根分区，没有时取最大的已挂载分区）
	CapacityKindPodSlots   = "pod_slots"   // 整个集群按内存申请量还能放多少
)

// 多久用完的几种情况
const (
	CapacityEtaDays         = "days"              // 照现在的涨法若干天后满
	CapacityEtaNever        = "never"             // 不涨或在降
	CapacityEtaInsufficient = "insufficient_data" // 数据不到 MinDays 天，不预测
	CapacityEtaAlready      = "already"           // 已经满了
)

// 申请的和实际用的：一项资源的判断
const (
	RightsizeTight     = "tight"      // 实际 P95 顶着上限
	RightsizeUnder     = "under"      // 实际 P95 超过申请
	RightsizeOver      = "over"       // 实际 P95 不到申请的 OverRatio
	RightsizeFine      = "fine"       // 合适
	RightsizeNoRequest = "no_request" // 没写申请，没法比
	RightsizeNoData    = "no_data"    // 实际用量的数据不够
)

// 建议的代码
const (
	SuggestRaiseLimit   = "raise_limit"   // 上限调高（顶着上限在用）
	SuggestRaiseRequest = "raise_request" // 申请调高（实际比申请多）
	SuggestLowerRequest = "lower_request" // 申请调低（实际不到一半）；只降申请，不降上限
)

var (
	// ErrCapacityNotFound 没有这个预测对象 / 这个工作负载没有建议
	ErrCapacityNotFound = errors.New("没有这一项")
	// ErrCapacityNotPlanable 这个对象不能生成方案（类型不在方案能改的类型里）
	ErrCapacityNotPlanable = errors.New("这个对象现在不能生成方案")
)

// CapacityParams 容量的参数：都由后端定，随接口下发（页面上的说明按它写，⛔ 前端不另写一份）
type CapacityParams struct {
	HistoryDays     int     `json:"historyDays"`     // 预测看最近多少天每天的最大值
	MinDays         int     `json:"minDays"`         // 少于这么多天的数据不预测
	HorizonDays     int     `json:"horizonDays"`     // 往后推多少天
	WarnDays        int     `json:"warnDays"`        // 这么多天内会满：要处理
	CritDays        int     `json:"critDays"`        // 这么多天内会满：紧急
	AlertPct        float64 `json:"alertPct"`        // 用到这个比例就算吃紧（图上的告警线）
	DiskFullPct     float64 `json:"diskFullPct"`     // 节点系统盘用到这个比例算满（kubelet 默认剩 10% 时驱逐 Pod）；其余种类按 100
	UsageWindowDays int     `json:"usageWindowDays"` // 实际用量取最近多少天
	MinUsageHours   int     `json:"minUsageHours"`   // 实际用量少于这么多小时不判
	OverRatio       float64 `json:"overRatio"`       // 实际 P95 < 申请 × 它 → 申请多了
	TightRatio      float64 `json:"tightRatio"`      // 实际 P95 ≥ 上限 × 它 → 顶着上限
	SuggestFactor   float64 `json:"suggestFactor"`   // 建议的申请 = 实际 P95 × 它
	LimitFactor     float64 `json:"limitFactor"`     // 建议的上限 = 实际最大值 × 它
	MemStepBytes    int64   `json:"memStepBytes"`    // 内存建议值向上取整到它的倍数
	CPUStepCores    float64 `json:"cpuStepCores"`    // CPU 建议值向上取整到它的倍数
}

// DefaultCapacityParams 设计文档的取值；实际用量的窗口受 ClickHouse 保留期（7 天）限制
func DefaultCapacityParams() CapacityParams {
	return CapacityParams{
		HistoryDays: 30, MinDays: 7, HorizonDays: 30, WarnDays: 30, CritDays: 7, AlertPct: 85, DiskFullPct: 90,
		UsageWindowDays: 7, MinUsageHours: 24,
		OverRatio: 0.5, TightRatio: 0.95, SuggestFactor: 1.3, LimitFactor: 1.2,
		MemStepBytes: 64 << 20, CPUStepCores: 0.05,
	}
}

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
	// Mount 节点系统盘的挂载点；其余种类为空串
	Mount         string  `json:"mount"`
	CapacityBytes int64   `json:"capacityBytes"` // 卷的容量 / 节点的内存或系统盘 / 集群可分配的内存
	UsedBytes     int64   `json:"usedBytes"`     // 现在用了（或申请了）多少
	NowPct        float64 `json:"nowPct"`
	// FullPct 用到多少算满（预测与图上的满线都按它）：节点系统盘是 CapacityParams.DiskFullPct，其余 100
	FullPct float64 `json:"fullPct"`
	// WeeklyGrowthPct 每周涨几个百分点；数据不够时为 null
	WeeklyGrowthPct *float64    `json:"weeklyGrowthPct"`
	Days            int         `json:"days"` // 有几天的数据
	Eta             CapacityEta `json:"eta"`
	Tone            string      `json:"tone"` // "" / warn / crit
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
}

// CapacityFirst 最先用完的那一项
type CapacityFirst struct {
	Key  string  `json:"key"`
	Days float64 `json:"days"`
}

// CapacityOverRequested 申请多了的合计（只算内存）
type CapacityOverRequested struct {
	Bytes    int64 `json:"bytes"`
	Services int   `json:"services"`
}

// CapacityUnderRequested 申请不够或顶着上限的工作负载
type CapacityUnderRequested struct {
	Count int                `json:"count"`
	Items []CapacityWorkload `json:"items"`
}

// CapacitySummary 页面顶上的四个数
type CapacitySummary struct {
	First *CapacityFirst `json:"first"` // 没有会满的为 null
	// RequestedPct 内存的申请量占集群可分配内存的比例；没有快照时为 null
	RequestedPct     *float64               `json:"requestedPct"`
	RequestedBytes   int64                  `json:"requestedBytes"`
	AllocatableBytes int64                  `json:"allocatableBytes"`
	OverRequested    CapacityOverRequested  `json:"overRequested"`
	UnderRequested   CapacityUnderRequested `json:"underRequested"`
}

// CapacityForecastList GET /capacity/forecasts
type CapacityForecastList struct {
	Items      []CapacityForecast `json:"items"`
	Summary    CapacitySummary    `json:"summary"`
	ComputedAt string             `json:"computedAt"` // 最近一次算的时刻；还没算过为空串
	Params     CapacityParams     `json:"params"`
}

// CapacityWorkload 一个工作负载
type CapacityWorkload struct {
	Kind      string `json:"kind"` // Deployment / StatefulSet / DaemonSet
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// ResourceUse 一项资源：申请、上限、实际（CPU 单位是核，内存是字节；没有为 null）
type ResourceUse struct {
	Request *float64 `json:"request"`
	Limit   *float64 `json:"limit"`
	P95     *float64 `json:"p95"`
	Max     *float64 `json:"max"`
	Verdict string   `json:"verdict"`
}

// RightsizingContainer 一个容器的 CPU 与内存
type RightsizingContainer struct {
	Name   string      `json:"name"`
	CPU    ResourceUse `json:"cpu"`
	Memory ResourceUse `json:"memory"`
}

// RightsizingSuggestion 建议改成多少（只针对最要紧的一项）
type RightsizingSuggestion struct {
	Code      string   `json:"code"`
	Container string   `json:"container"`
	Resource  string   `json:"resource"` // cpu / memory
	From      *float64 `json:"from"`     // 现在的值；没写为 null
	To        float64  `json:"to"`
	// Savings 申请调低时所有 Pod 合计省下多少（CPU 是核，内存是字节）；其余为 0
	Savings float64 `json:"savings"`
}

// RightsizingItem 一个工作负载
type RightsizingItem struct {
	Workload   CapacityWorkload       `json:"workload"`
	Pods       int                    `json:"pods"`
	Containers []RightsizingContainer `json:"containers"`
	Suggestion *RightsizingSuggestion `json:"suggestion"`
	Verdict    string                 `json:"verdict"`
	// Planable 能不能直接生成方案（对象类型在方案能改的类型里，见 PlanTargetKinds）
	Planable bool `json:"planable"`
	// PlanOpen 这一项已有从容量页生成、还没结束的方案（看不到方案的人一律 false）
	PlanOpen  bool    `json:"planOpen"`
	DataHours float64 `json:"dataHours"` // 实际用量覆盖了多少小时
}

// RightsizingRest 列表之外的工作负载
type RightsizingRest struct {
	Fine   int `json:"fine"`   // 合适
	NoData int `json:"noData"` // 实际用量的数据不够或没写申请
}

// CapacityRightsizing GET /capacity/rightsizing
type CapacityRightsizing struct {
	Items      []RightsizingItem `json:"items"`
	Rest       RightsizingRest   `json:"rest"`
	ComputedAt string            `json:"computedAt"`
	Params     CapacityParams    `json:"params"`
	// Plans 从容量页生成的方案（最近的在前，最多 CapacityPlansShown 个）；读的时候现取，不存
	Plans []ActionPlan `json:"plans"`
}

// CapacityPlansShown 容量页列出最近几个从这里生成的方案
const CapacityPlansShown = 10
