package aiops

import (
	"maps"
	"sync"

	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/common/logger"
)

// 「什么问题」的写法：信号类型 + 原因码，各语言的说法在 wording 包。给人的（通知标题与升级那句、检测写下的 Detail）经 ReasonWords，
// 给模型的（检测写下的 ModelDetail、工具结果里的原因码）经 ReasonForModel；两种写法出自下面同一组码表。
// 页面上的同一组叫法在前端的语言文件里（容器原因：atlhyper_web/src/i18n/locales/pod-reasons.ts），中文逐条相同由测试核对。
// 没登记的原因码写成「其他原因」并留日志，⛔ 不把原码直接写给人看

var reasonLog = logger.Module("AIOps-Reason")

// ContainerReasonWords 容器原因 → 说法的整张表（副本；核对页面的同一份用）
func ContainerReasonWords(lang wording.Language) map[string]string {
	return maps.Clone(wording.Of(lang).Words.ContainerReasons)
}

// ProblemLabel 一个问题（信号类型 + 原因码）写成话，如「容器异常（内存超限被终止）」；原因码经 ReasonWords
func ProblemLabel(signal, reason string) string {
	return ProblemLabelIn(wording.Of(wording.Default), signal, reason)
}

// ProblemLabelIn 同 ProblemLabel，用一种语言写
func ProblemLabelIn(c *wording.Copy, signal, reason string) string {
	label, ok := c.Words.Signals[signal]
	if !ok {
		label = c.Words.Signals[SignalOther]
	}
	if reason == "" {
		return label
	}
	if signal == SignalContainerCrash && reason == reasonNotReady { // 没就绪不是「异常退出」：几种语言都只说没就绪
		return c.Words.Signals[SignalNotReady]
	}
	return wording.Fill(c.Words.WithReason, "problem", label, "reason", ReasonWordsIn(c, signal, reason))
}

// reasonNotReady 容器在运行、没就绪
const reasonNotReady = "NotReady"

// ownContainerReasons 容器原因里 AtlHyper 自己的码（检测自己的判断、kubectl 状态一列的叫法；K8s 的 reason 字段里没有这些名字）。
// 表里其余的是 K8s 自己的原因名
var ownContainerReasons = map[string]bool{"RecentCrash": true, reasonNotReady: true, ReasonPodTerminating: true}

// reasonTable 一个信号的码表：原因码 → 说法，以及哪些码是 AtlHyper 自己的（其余是 K8s 自己的原因名）
type reasonTable struct {
	words func(w *wording.Words) map[string]string
	own   func(code string) bool
}

func ownCodeIn(set map[string]bool) func(string) bool {
	return func(code string) bool { return set[code] }
}
func noOwnCode(string) bool  { return false }
func allOwnCode(string) bool { return true }

func containerReasons(w *wording.Words) map[string]string  { return w.ContainerReasons }
func jobFailureReasons(w *wording.Words) map[string]string { return w.JobFailureReasons }
func nodeDownReasons(w *wording.Words) map[string]string   { return w.NodeDownReasons }
func platformReasons(w *wording.Words) map[string]string   { return w.PlatformReasons }
func rolloutReasons(w *wording.Words) map[string]string    { return w.RolloutReasons }
func usualReasons(w *wording.Words) map[string]string      { return w.UsualReasons }

// reasonTables 有固定码表的信号
var reasonTables = map[string]reasonTable{
	SignalContainerCrash: {containerReasons, ownCodeIn(ownContainerReasons)},
	SignalNotReady:       {containerReasons, ownCodeIn(ownContainerReasons)},
	SignalJobFailed:      {jobFailureReasons, noOwnCode},
	SignalNodeDown:       {nodeDownReasons, allOwnCode}, // detect/aiops/nodedown 的 Reason*
	SignalRolloutStuck:   {rolloutReasons, allOwnCode},
	SignalPodNetwork:     {platformReasons, allOwnCode},
	SignalDiskSlow:       {platformReasons, allOwnCode},
	SignalEtcd:           {platformReasons, allOwnCode},
	SignalDatastore:      {platformReasons, allOwnCode},
	SignalClusterDNS:     {platformReasons, allOwnCode},
	SignalAPMErrors:      {usualReasons, allOwnCode},
	SignalAPMLatency:     {usualReasons, allOwnCode},
	SignalLogErrors:      {usualReasons, allOwnCode},
	SignalRequestDrop:    {usualReasons, allOwnCode},
}

// unknownReasons 已经留过日志的没登记原因码（每个只记一次）
var unknownReasons sync.Map

// ReasonWords 一个原因码写成话（不带信号名）：工作负载不可用的取值是百分比；有码表的信号查表，没登记的写「其他原因」并留日志；
// 其余信号（K8s 事件的原因、告警条件的指标等，本身就是给人看的叫法）原样
func ReasonWords(signal, reason string) string {
	return ReasonWordsIn(wording.Of(wording.Default), signal, reason)
}

// ReasonWordsIn 同 ReasonWords，用一种语言写
func ReasonWordsIn(c *wording.Copy, signal, reason string) string {
	if reason == "" {
		return ""
	}
	if signal == SignalWorkloadUnavailable {
		return reason + "%"
	}
	table, ok := reasonTables[signal]
	if !ok {
		return reason
	}
	if words, ok := table.words(&c.Words)[reason]; ok {
		return words
	}
	if _, seen := unknownReasons.LoadOrStore(signal+"/"+reason, true); !seen {
		reasonLog.Warn("原因码没有登记说法，写成「其他原因」", "signal", signal, "reason", reason)
	}
	return c.Words.OtherReason
}

// ReasonForModel 一个原因码交给模型的写法：K8s 自己的原因名原样（模型认原名；码表里没登记的 K8s 原因同样原样），
// AtlHyper 自己的码写「说法（原码）」，不把只有 AtlHyper 懂的码单独交出去；工作负载不可用写百分比，没有码表的信号原样
func ReasonForModel(signal, reason string) string {
	if reason == "" {
		return ""
	}
	if signal == SignalWorkloadUnavailable {
		return reason + "%"
	}
	table, ok := reasonTables[signal]
	if !ok || !table.own(reason) {
		return reason
	}
	c := wording.Of(wording.Default)
	words, ok := table.words(&c.Words)[reason]
	if !ok {
		words = c.Words.OtherReason
	}
	return words + "（" + reason + "）"
}
