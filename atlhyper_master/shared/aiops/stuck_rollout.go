package aiops

import (
	"time"

	"AtlHyper/atlhyper_master/shared/wording"
)

// MetricRolloutStuck 「发布卡住」的指标名（detect/aiops/stuckrollout 写，归到 SignalRolloutStuck）
const MetricRolloutStuck = "rollout_stuck"

// 发布卡住的原因码：新版本的 Pod 停在哪一步
const (
	RolloutImagePull     = "image_pull"    // 拉不到镜像
	RolloutCrashing      = "crashing"      // 起来就退出
	RolloutCannotStart   = "cannot_start"  // 容器建不起来（配置、挂载有误等）
	RolloutUnschedulable = "unschedulable" // 排不上节点
	RolloutNotReady      = "not_ready"     // 在运行，就绪检查一直没过
	RolloutNoPods        = "no_pods"       // 控制器建不出 Pod（配额、准入拒绝等）
	RolloutStarting      = "starting"      // 还没起来，看不出别的原因
)

// StuckRollout 一次过了期限还没完成的发布
type StuckRollout struct {
	SubjectKey string
	// Since 最近一次有进展是什么时候：之后没有新的 Pod 起来
	Since  time.Time
	Reason string
	// Container 停在哪个容器上；排不上节点、建不出 Pod 时为空
	Container string
	// OldServing 旧版本还有副本在接请求；Available / Desired 能接请求的有几个、要几个（新旧都算）
	OldServing         bool
	Available, Desired int
	// Held 工作负载这一类这一轮没采到、看的是上一份：不算新证据
	Held bool
}

// Words 给人看的一句：多久没起来、旧的还在不在、卡在哪
func (s StuckRollout) Words(at time.Time) string { return s.WordsIn(wording.Of(wording.Default), at) }

// WordsIn 同 Words，用一种语言写
func (s StuckRollout) WordsIn(c *wording.Copy, at time.Time) string {
	t := &c.Summary
	serving := t.RolloutOldServing
	switch {
	case s.Available == 0:
		serving = t.RolloutNoneServing
	case !s.OldServing:
		serving = wording.Fill(t.RolloutSomeServing, "available", s.Available, "desired", s.Desired)
	}
	why := ReasonWordsIn(c, SignalRolloutStuck, s.Reason)
	if s.Container != "" {
		why = wording.Fill(t.RolloutContainerStop, "container", s.Container, "why", why)
	}
	return wording.Fill(t.RolloutStuck, "span", SpanWordsIn(c, at.Sub(s.Since)), "serving", serving, "why", why)
}

// SpanWordsIn 多久：两小时以内写分钟，两天以内写小时，再久写天
func SpanWordsIn(c *wording.Copy, d time.Duration) string {
	switch {
	case d < 2*time.Hour:
		return wording.Fill(c.Summary.SpanMinutes, "n", int(d.Minutes()))
	case d < 48*time.Hour:
		return wording.Fill(c.Summary.SpanHours, "n", int(d.Hours()))
	}
	return wording.Fill(c.Summary.SpanDays, "n", int(d.Hours()/24))
}
