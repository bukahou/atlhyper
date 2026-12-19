// atlhyper_master_v2/model/capacity.go
// 容量（S6）：什么东西多久会用完；申请的资源和实际用的差多少
package model

import (
	"errors"
	"strings"
)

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
	// CapacityEtaAfterJump 最后一天刚跳上去、之后还没有数据：看不出是一次性的还是开始持续地涨，先不估
	CapacityEtaAfterJump = "after_jump"
)

// 「现在用了多少」的出处（CapacityForecast.NowSource）
const (
	CapacityNowLive     = "live"      // 实时读数：节点的与节点页同一个（指标快照），存储卷取 kubelet 统计，集群申请量取 K8s 快照
	CapacityNowDailyMax = "daily_max" // 没有实时读数：最近一次计算时当天的最大值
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
	// ErrCapacityStale 建议是按旧的情况算的：缓存已失效（见 CapacityRightsizing.SuggestionsUnavailable），
	// 或当前快照里的原值（申请 / 上限）、调低申请时的 Pod 数与算建议时不同；等下一次计算
	ErrCapacityStale = errors.New("建议是按旧的情况算的，等下一次计算")
	// ErrCapacityNoSnapshot 生成方案前要按集群快照核对建议，而这个集群现在没有快照
	ErrCapacityNoSnapshot = errors.New("这个集群现在没有快照，核对不了建议")
	// ErrCapacityTargetMissing 快照里找不到建议改的工作负载或容器
	ErrCapacityTargetMissing = errors.New("集群里找不到建议改的工作负载或容器")
	// ErrCapacityLowerUnproven 调低申请只有估算：证明不了实际用量首末之间一直有读数（见 RightsizingItem.LowerHeld）
	ErrCapacityLowerUnproven = errors.New("证明不了实际用量中间一直有读数，调低申请只给估算、不生成方案")
)

// 建议暂不可用的原因（RightsizingUnavailable.Code）：缓存的建议失效时先不给（调高、调低都不给），下一次计算后恢复
const (
	RightsizingOutdated      = "outdated"       // 改版前算的（记录没有版本或版本旧）
	RightsizingExpired       = "expired"        // 过了有效期（一个计算间隔）还没重算
	RightsizingClockAhead    = "clock_ahead"    // 计算时刻晚于现在
	RightsizingParamsChanged = "params_changed" // 算的时候用的参数与现在的不同
)

// RightsizingUnavailable 这一次计算的建议暂不可用：原因与有效期
type RightsizingUnavailable struct {
	Code string `json:"code"`
	// ValidUntil 这一次计算的建议有效到什么时候（计算时刻 + 计算间隔，UTC RFC 3339）
	ValidUntil string `json:"validUntil"`
}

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
	// JumpMinPct / JumpFactor 一次性的跳变：相邻两天（系统盘与存储卷另看今天的最大值与现在）差了至少 JumpMinPct 个百分点，
	// 且是平常每天变化（中位数）的 JumpFactor 倍以上。跳变不算进涨速；连着两天往同一个方向大涨大降算持续的涨跌，不算跳变
	JumpMinPct float64 `json:"jumpMinPct"`
	JumpFactor float64 `json:"jumpFactor"`
}

// DefaultCapacityParams 设计文档的取值；实际用量的窗口受 ClickHouse 保留期（7 天）限制
func DefaultCapacityParams() CapacityParams {
	return CapacityParams{
		HistoryDays: 30, MinDays: 7, HorizonDays: 30, WarnDays: 30, CritDays: 7, AlertPct: 85, DiskFullPct: 90,
		UsageWindowDays: 7, MinUsageHours: 24,
		OverRatio: 0.5, TightRatio: 0.95, SuggestFactor: 1.3, LimitFactor: 1.2,
		MemStepBytes: 64 << 20, CPUStepCores: 0.05,
		JumpMinPct: 5, JumpFactor: 5,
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

// CapacityOverRequested 申请多了的合计（只算内存）
type CapacityOverRequested struct {
	Bytes    int64 `json:"bytes"`
	Services int   `json:"services"`
}

// CapacityUnderRequested 申请不够或顶着上限的工作负载
type CapacityUnderRequested struct {
	Count int                      `json:"count"`
	Items []CapacityListedWorkload `json:"items"`
}

// CapacityListedWorkload 列给人看的工作负载：Label 是显示的名字（命名空间/名字；同一命名空间里有同名的不同类型时为 命名空间/类型/名字），一份列表里互不相同
type CapacityListedWorkload struct {
	CapacityWorkload
	Label string `json:"label"`
}

// ListedWorkloads 给一组工作负载配上显示的名字（顺序不变）
func ListedWorkloads(ws []CapacityWorkload) []CapacityListedWorkload {
	same := map[string]int{}
	for _, w := range ws {
		same[w.Namespace+"/"+w.Name]++
	}
	out := make([]CapacityListedWorkload, 0, len(ws))
	for _, w := range ws {
		label := w.Namespace + "/" + w.Name
		if same[label] > 1 {
			label = w.Namespace + "/" + strings.ToLower(w.Kind) + "/" + w.Name
		}
		out = append(out, CapacityListedWorkload{CapacityWorkload: w, Label: label})
	}
	return out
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
	// Compared 有足够的实际用量、比得了「申请的和实际用的」的工作负载个数；0 时上面两项是「还比不了」，不是「没有」
	Compared int `json:"compared"`
}

// CapacityForecastList GET /capacity/forecasts
type CapacityForecastList struct {
	Items      []CapacityForecast `json:"items"`
	Summary    CapacitySummary    `json:"summary"`
	ComputedAt string             `json:"computedAt"` // 最近一次算的时刻；还没算过为空串
	// DataDays 各项里最长有几天每天的最大值（预测最多看 Params.HistoryDays 天）；还没算过为 0
	DataDays int            `json:"dataDays"`
	Params   CapacityParams `json:"params"`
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
	DataHours float64 `json:"dataHours"` // 实际用量从最早到最晚的读数跨了多少小时
	// LowerHeld 某项资源申请多了、但证明不了实际用量首末之间一直有读数，没给调低申请的建议（只给估算）；没有这种情况为 null。
	// 原因与数见 RightsizingHeld；按整点小时算，CPU 与内存各算各的
	LowerHeld *RightsizingHeld `json:"lowerHeld"`
}

// 证明不了、没给调低申请的原因（RightsizingHeld.Reason）
const (
	RightsizingHeldNoHourly = "no_hourly" // 这批读数没带按小时的样本情况（Agent 是旧版）
	RightsizingHeldShort    = "short"     // 有读数的小时并起来不到 MinUsageHours
	RightsizingHeldGaps     = "gaps"      // 从第一个有读数的小时到最近一个整点小时，有读数的不到 NeedPct
	RightsizingHeldReplica  = "replica"   // 现在的 Pod 里有的没有持续到现在的读数
)

// RightsizingHeld 没给调低申请的建议：哪个容器的哪项资源、为什么（Reason）、相应的数，与有证明时会给的估算
type RightsizingHeld struct {
	Container string `json:"container"`
	Resource  string `json:"resource"`
	Reason    string `json:"reason"`
	// CoverageHours 有读数的小时数（short：并起来的；gaps：首末之间有读数的）；其余原因为 0
	CoverageHours float64 `json:"coverageHours"`
	NeedHours     float64 `json:"needHours"`  // short：至少要多少小时
	ShortHours    float64 `json:"shortHours"` // short：还差多少小时
	SpanHours     float64 `json:"spanHours"`  // gaps：从第一个有读数的小时到最近一个整点小时共多少小时
	NeedPct       float64 `json:"needPct"`    // gaps / replica：中间至少要有读数的小时占比（%）
	// UncoveredPods / Pods replica：现在的 Pod 里有几个没有持续的读数、现在共几个 Pod
	UncoveredPods int `json:"uncoveredPods"`
	Pods          int `json:"pods"`
	// Estimate 有证明时会给的调低建议：只作估算，不能生成方案
	Estimate *RightsizingSuggestion `json:"estimate"`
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
	// SuggestionsUnavailable 这一次计算的建议暂不可用（各项 suggestion 为 null、planable 为 false）；可用或还没算过为 null。读的时候判，不存
	SuggestionsUnavailable *RightsizingUnavailable `json:"suggestionsUnavailable"`
}

// CapacityPlansShown 容量页列出最近几个从这里生成的方案
const CapacityPlansShown = 10
