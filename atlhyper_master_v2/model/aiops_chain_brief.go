// atlhyper_master_v2/model/aiops_chain_brief.go
// 事件页第一屏要的归纳（随故障链给）：侧卡画哪一环与它的线、影响、到现在知道的、开始前不久的那次发布；
// 以及事件的变化与这段时间的变更排在一起的时间线。判断与数都在后端，页面只套文案
package model

import (
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// 一环现在算什么情况（ChainLane.Health）：页面先列有问题的，其余收成一句
const (
	ChainHealthProblem   = "problem"   // 有异常信号、被终止过，或是归并带出来的（源头、受影响、被连带）
	ChainHealthQuiet     = "quiet"     // 取到了曲线，没有发现异常
	ChainHealthUnchecked = "unchecked" // 只有曲线，没有单独检测过（数据库）：⛔ 不说成没有异常
	ChainHealthUnknown   = "unknown"   // 没有异常信号，曲线也没取到：说不准，⛔ 不说成正常
)

// ChainBrief 事件页第一屏要的归纳
type ChainBrief struct {
	// FocusLane 侧卡画哪一环（ChainLane.Key）：出问题的那一环；没有能画的（从外面打不开的事件：外部一行画的是打开要多久，看不出打不开）为空串
	FocusLane string `json:"focusLane"`
	// Line 那一环同一个指标的告警线；这个指标上没有线为 null
	Line *ChainLine `json:"line"`
	// Impact 影响：几句，按要紧程度排；取不到请求数、探测结果时为空数组
	Impact []Phrase `json:"impact"`
	// Known 到现在知道的：指标从多少变到多少、开始前不久有没有发布；都没有为空数组
	Known []Phrase `json:"known"`
	// Nearby 开始前后几分钟里，不在这起事件里、可能要看的事（现在只有哪台节点的网口断过）：只说同一时刻有，不说是它引起的；没有为空数组
	Nearby []Phrase `json:"nearby"`
	// Suspect 开始之前不久的那次发布（不想等调查时先看它）；没有为 null
	Suspect *ChainSuspect `json:"suspect"`
}

// 告警线从哪来（ChainLine.Basis）
const (
	ChainLineCondition = "condition" // 告警条件设的线（名字与阈值只给能看通知设置的人）
	ChainLineBuiltin   = "builtin"   // 系统自己判异常的固定门槛
)

// ChainLine 告警线
type ChainLine struct {
	Value float64 `json:"value"`
	Unit  string  `json:"unit"`
	Basis string  `json:"basis"`
}

// ChainSuspect 开始之前不久的一次发布
type ChainSuspect struct {
	Key           string `json:"key"` // 变更对象键
	Namespace     string `json:"namespace"`
	Name          string `json:"name"`
	At            string `json:"at"`            // RFC 3339（UTC）
	BeforeSeconds int64  `json:"beforeSeconds"` // 比源头开始出问题早多久
	// From、To 换镜像的发布：前后的镜像标签；不是换镜像为空串
	From string `json:"from"`
	To   string `json:"to"`
}

// WithoutConditionLine 去掉告警条件设的线的副本（没有通知设置权限的人看不到条件的阈值）；没有这样的线时原样返回
func (c *IncidentChain) WithoutConditionLine() *IncidentChain {
	if c == nil || c.Brief.Line == nil || c.Brief.Line.Basis != ChainLineCondition {
		return c
	}
	cp := *c
	cp.Brief.Line = nil
	return &cp
}

// IncidentTimelineEntry 时间线的一条：事件自己的变化，或这段时间里与它有关的一次变更（另一项为 null）
type IncidentTimelineEntry struct {
	At     string                      `json:"at"` // RFC 3339（UTC）
	Event  *aiops.IncidentTimelineItem `json:"event"`
	Change *ChangeItem                 `json:"change"`
}

// LaneRequests 出问题期间这一环收到的请求与其中失败的（只供归纳影响，不出接口）
type LaneRequests struct{ Total, Failed int64 }

// IncidentTimelineOf 事件自己的变化与有关的变更按时间排在一起，早的在前；同一刻先列变更（它可能是原因）
func IncidentTimelineOf(events []aiops.IncidentTimelineItem, changes []ChangeItem) []IncidentTimelineEntry {
	out := make([]IncidentTimelineEntry, 0, len(events)+len(changes))
	for i := range changes {
		out = append(out, IncidentTimelineEntry{At: changes[i].At, Change: &changes[i]})
	}
	for i := range events {
		out = append(out, IncidentTimelineEntry{At: events[i].At.UTC().Format(time.RFC3339), Event: &events[i]})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At }) // RFC 3339（UTC、到秒）按字面即按时间
	return out
}
