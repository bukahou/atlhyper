// atlhyper_master_v2/model/capacity_rightsizing.go
// 容量：申请的资源和实际用的差多少（建议改成多少、证明不了时为什么不给）

package model

import (
	"strings"
)

// 申请的和实际用的：一项资源的判断
const (
	RightsizeTight     = "tight"      // 实际 P95 顶着上限，或 CPU 经常被限流
	RightsizeUnder     = "under"      // 实际 P95 超过申请
	RightsizeOver      = "over"       // 实际 P95 不到申请的 OverRatio
	RightsizeFine      = "fine"       // 合适
	RightsizeNoRequest = "no_request" // 没写申请，没法比
	RightsizeNoData    = "no_data"    // 实际用量的数据不够
)

// 建议的代码
const (
	SuggestRaiseLimit   = "raise_limit"   // 上限调高（顶着上限在用，或 CPU 经常被限流）
	SuggestRaiseRequest = "raise_request" // 申请调高（实际比申请多）
	SuggestLowerRequest = "lower_request" // 申请调低（实际不到一半）；只降申请，不降上限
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

// CapacityOverRequested 申请多了的合计（只算内存）
type CapacityOverRequested struct {
	Bytes    int64 `json:"bytes"`
	Services int   `json:"services"`
}

// CapacityUnderRequested 申请不够或顶着上限的工作负载
type CapacityUnderRequested struct {
	Count int                      `json:"count"`
	Items []CapacityListedWorkload `json:"items"` // 最要紧的两个，全部在 rightsizing 表里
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
	// ThrottledPct 只有 CPU 有：最近一天里被限流的时间段占百分之几，几个 Pod 取最厉害的。
	// 不经常被限（见 CapacityParams.ThrottledPct、ThrottledMinutes）、没设上限、没采到时为 null
	ThrottledPct *float64 `json:"throttledPct"`
}

// RightsizingContainer 一个容器的 CPU 与内存
type RightsizingContainer struct {
	Name string `json:"name"`
	// Sidecar 写成初始化容器、一直跑到 Pod 结束的：列出申请与实际用量，不参与判断、不给建议（还不能在这里改它）
	Sidecar bool        `json:"sidecar"`
	CPU     ResourceUse `json:"cpu"`
	Memory  ResourceUse `json:"memory"`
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
	// ThrottledPct 因为经常被限流才建议调高上限的：最近一天里被限的时间段占百分之几；别的理由为 null
	ThrottledPct *float64 `json:"throttledPct"`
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
	PlanOpen bool `json:"planOpen"`
	// OpenPlanID 那一份方案的编号；没有、或看不到方案的人为空串
	OpenPlanID string  `json:"openPlanId"`
	DataHours  float64 `json:"dataHours"` // 实际用量从最早到最晚的读数跨了多少小时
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
	// TooShort noData 里有读数、只是还不满 MinUsageHours 小时的（刚装好、刚上线）：再等等就比得出来
	TooShort int `json:"tooShort"`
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
