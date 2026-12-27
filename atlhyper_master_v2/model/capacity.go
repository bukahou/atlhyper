// atlhyper_master_v2/model/capacity.go
// 容量（S6）：什么东西多久会用完；申请的资源和实际用的差多少
package model

// 这里是两部分共用的参数、页面顶上的数与错误；预测在 capacity_forecast.go，申请与实际在 capacity_rightsizing.go

import (
	"errors"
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
	// ThrottledPct / ThrottledMinutes 最近一天里 CPU 被限流的时间段占到 ThrottledPct %、合起来有 ThrottledMinutes 分钟：上限偏低。
	// 实际用量是 30 秒一次的平均，几百毫秒的尖峰看不出来，要靠这一项。只在启动那几分钟被限的够不到 ThrottledMinutes，不算
	ThrottledPct     float64 `json:"throttledPct"`
	ThrottledMinutes float64 `json:"throttledMinutes"`
	// ThrottledLimitFactor 因为被限流建议的上限 = 现在的上限 × 它（被压住的那部分量不出来，先加一半再看）
	ThrottledLimitFactor float64 `json:"throttledLimitFactor"`
}

// DefaultCapacityParams 设计文档的取值；实际用量的窗口受 ClickHouse 保留期（7 天）限制
func DefaultCapacityParams() CapacityParams {
	return CapacityParams{
		HistoryDays: 30, MinDays: 7, HorizonDays: 30, WarnDays: 30, CritDays: 7, AlertPct: 85, DiskFullPct: 90,
		UsageWindowDays: 7, MinUsageHours: 24,
		OverRatio: 0.5, TightRatio: 0.95, SuggestFactor: 1.3, LimitFactor: 1.2,
		MemStepBytes: 64 << 20, CPUStepCores: 0.05,
		JumpMinPct: 5, JumpFactor: 5,
		ThrottledPct: ThrottlingHighPct, ThrottledMinutes: 10, ThrottledLimitFactor: 1.5,
	}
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
	// TooShort 实际用量已经在采、只是还不满 params.minUsageHours 小时的工作负载个数
	TooShort int `json:"tooShort"`
}
