package aiops

import (
	"context"
	"errors"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/wording"
)

// 计划内的中断：事先就知道会断的（策略只能停旧起新的发布、人设好的维护时段、先封锁再下线的节点）。照样记成事件，但不通知、不自动调查、不算进统计；
// 到点没恢复就转成正常故障。判断在 aiops/expected，引擎记着哪几起是计划内的

// 计划内的中断从哪来
const (
	ExpectedKindRollout = "rollout" // 发布时注定的中断
	ExpectedKindWindow  = "window"  // 维护时段
	ExpectedKindCordon  = "cordon"  // 先封锁再下线的节点
)

// 事件列表按计划内的中断筛选（IncidentQueryOpts.Expected）
const (
	ExpectedExclude = database.ExpectedExclude
	ExpectedOnly    = database.ExpectedOnly
)

// ExpectedInterruption 一起计划内的中断
type ExpectedInterruption struct {
	Kind  string
	Ref   string // 来源自己认的编号（发布：哪几个工作负载；维护时段：时段编号；节点：节点名）；只有写它的来源读
	Label string // 给人看的名字（发布：工作负载名；维护时段：时段名；节点：节点名）
	// Until 到这一刻还没恢复就转成正常故障
	Until time.Time
}

// InterruptionSignal 出的是哪一类问题。认哪几类由各来源自己定：发布只认「不可用」的两类，维护时段都认
type InterruptionSignal string

const (
	SignalUnreachable InterruptionSignal = "unreachable" // 从外面打不开
	SignalUnavailable InterruptionSignal = "unavailable" // 工作负载没有可用的副本
	SignalAnyOther    InterruptionSignal = "other"       // 其余的都是：错误率、延迟、资源、崩溃、只有依赖传来的风险……
)

// InterruptionState 这一刻还断不断
type InterruptionState string

const (
	InterruptionDown    InterruptionState = "down"    // 还断着
	InterruptionUp      InterruptionState = "up"      // 已经恢复（可能还在等确认）
	InterruptionUnknown InterruptionState = "unknown" // 这一轮没有读数
)

// InterruptionQuery 问「这起中断是不是计划内的」时交代的情况
type InterruptionQuery struct {
	ClusterID string
	Subject   string // 事件的主体键
	Host      string // 从外面打不开的：域名；其余为空
	Signal    InterruptionSignal
	// BrokeAt 这一段中断从什么时候开始（从外面打不开的：连续失败里最早那次探测；其余的：开始过线的时刻）；不知道为零
	BrokeAt time.Time
	State   InterruptionState
	// OtherSignal 复查时才有：按计划内记下之后，同一个对象又出了别的问题。算不算转成正常故障由来源自己定
	OtherSignal bool
	Now         time.Time
}

// ErrInterruptionNotReady 现在还说不准：判断要看的数据比中断开始得早，等下一轮再问
var ErrInterruptionNotReady = errors.New("判断是不是计划内的中断：数据还没到")

// InterruptionVerdict 计划内的中断每轮复查的结论
type InterruptionVerdict string

const (
	InterruptionHold     InterruptionVerdict = "hold"     // 继续按计划内，先不关
	InterruptionClosable InterruptionVerdict = "closable" // 继续按计划内，确认恢复后就可以关
	InterruptionOverdue  InterruptionVerdict = "overdue"  // 转成正常故障
)

// 转成正常故障的原因
const (
	OverdueRolloutFailed = "rollout_failed" // 发布失败
	OverdueStillDown     = "still_down"     // 发布完成满 2 分钟还断着
	OverdueDeadline      = "deadline"       // 超过发布的期限还没完成
	OverdueNotCovered    = "not_covered"    // 又断了一次，这一次不在计划内
	OverdueOtherSignal   = "other_signal"   // 同一个对象又出了别的问题（错误率、延迟、资源……）
	OverdueCannotTell    = "cannot_tell"    // 到点了，读不到数据、认不出有没有恢复
	OverdueWindowEnded   = "window_ended"   // 维护时段结束时还断着
	OverdueNodeNotBack   = "node_not_back"  // 封锁着下线的节点满 15 分钟还没回来
)

// InterruptionReview 复查的结论
type InterruptionReview struct {
	Verdict InterruptionVerdict
	Reason  string // Overdue 时为什么转（Overdue*）
	// Updated 起止有变时的新值（发布完成后截止时刻提前、期间又发布了一次）；没变为 nil
	Updated *ExpectedInterruption
}

// ExpectedInterruptions 引擎里计划内的中断：开事件的一方（告警条件、自带检测）问、复查、查某一起现在还是不是计划内
type ExpectedInterruptions interface {
	// ExpectInterruption 要开的这一起是不是计划内的；不是为 nil。ErrInterruptionNotReady = 现在还说不准，其余错误按不是处理
	ExpectInterruption(ctx context.Context, q InterruptionQuery) (*ExpectedInterruption, error)
	// ReviewInterruption 复查一起计划内的事件；不是计划内的（或已经转过）返回 Hold、不做事
	ReviewInterruption(ctx context.Context, incidentID string, q InterruptionQuery) InterruptionReview
	// NoteOtherSignal 一起计划内的事件的对象又出了别的问题：下一次复查时交给来源定（InterruptionQuery.OtherSignal）
	NoteOtherSignal(incidentID string)
	// ExpectedState 这一起现在是不是计划内的、确认恢复后能不能关
	ExpectedState(incidentID string) (expected, closable bool)
	// CouldNotTell 这一起转成正常故障时读不到数据，之后还没确认它好没好；数据回来还坏着的，开它的一方发一次 TransitionStillDown
	CouldNotTell(incidentID string) bool
}

// ExpectedCauseText 原来算哪一种计划内：正在发布 checkout / 维护时段「每周重启路由器」 / 节点 node-3 先封锁再下线
func ExpectedCauseText(kind, label string) string {
	return expectedCause(wording.Of(wording.Default), kind, label)
}

func expectedCause(c *wording.Copy, kind, label string) string {
	cause, ok := c.Words.OverdueCause[kind]
	if !ok {
		cause = c.Words.OverdueCause[ExpectedKindRollout]
	}
	return wording.Fill(cause, "label", label)
}

// ExpectedOverdueText 转成正常故障的一句（给模型的时间线）
func ExpectedOverdueText(d ExpectedOverdueDetail) string {
	c := wording.Of(wording.Default)
	return wording.Fill(c.Summary.OverdueWhy, "sentence", ExpectedOverdueWhyIn(c, d))
}

// ExpectedOverdueWhyIn 原来算哪一种计划内、为什么现在算故障：「维护时段「升级」结束了还没好」
func ExpectedOverdueWhyIn(c *wording.Copy, d ExpectedOverdueDetail) string {
	planned, known := c.Now.Planned[d.Kind]
	if !known {
		planned = c.Now.Planned[ExpectedKindRollout]
	}
	cause := wording.Fill(planned, "label", d.Label)
	why, ok := c.Words.OverdueReasons[d.Reason]
	if !ok {
		return cause
	}
	return wording.Fill(why, "cause", cause)
}
