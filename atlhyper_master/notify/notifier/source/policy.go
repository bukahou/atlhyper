// atlhyper_master_v2/notifier/source/policy.go
// 事件的通知策略写成给人读的几行（起草复盘等给模型的材料用）。
// 每一行都拿一个样例变化去问 IncidentAlert（与真正发通知同一个判断）再按策略决定，⛔ 不另写一份规则
package source

import (
	"fmt"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/notify/notifier/template"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/severity"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
)

// maxFlapProbe 找「警告反复第几次发」时最多试到第几次（策略的阈值远小于它）
const maxFlapProbe = 100

// policyProbe 一种变化的样例
type policyProbe struct {
	label      string
	transition aiops.IncidentTransition
}

// IncidentPolicyLines 按当前策略，事件的哪些变化会发通知、发哪一种
func IncidentPolicyLines(policy *database.NotifyPolicy) []string {
	probes := []policyProbe{
		{"开立，严重度「高」以上（或没升级就升到「高」）", aiops.IncidentTransition{Kind: aiops.TransitionCreated, ToState: aiops.StateWarning, Severity: severity.High}},
		{"开立，严重度「中」「低」", aiops.IncidentTransition{Kind: aiops.TransitionCreated, ToState: aiops.StateWarning, Severity: severity.Medium}},
		{"警告反复", aiops.IncidentTransition{}}, // 第几次发：见 flapText
		{"升级为事件（开立时已经说过的不再说）", aiops.IncidentTransition{Kind: aiops.TransitionEscalated, ToState: aiops.StateIncident, ReachedIncident: true}},
		{"事件中严重度升高", aiops.IncidentTransition{Kind: aiops.TransitionSeverityRaised, ToState: aiops.StateIncident, ReachedIncident: true}},
		{"升级过的事件恢复后又出现", aiops.IncidentTransition{Kind: aiops.TransitionRecurred, ToState: aiops.StateIncident, ReachedIncident: true, Recurrence: 1}},
		{"升级过的事件进入恢复观察", aiops.IncidentTransition{Kind: aiops.TransitionRecoveryStarted, ToState: aiops.StateRecovery, ReachedIncident: true}},
		{"没升级过的事件进入恢复观察", aiops.IncidentTransition{Kind: aiops.TransitionRecoveryStarted, ToState: aiops.StateRecovery}},
	}
	lines := make([]string, 0, len(probes))
	for _, probe := range probes {
		if probe.transition.Kind == "" {
			lines = append(lines, probe.label+"："+flapText(policy))
			continue
		}
		lines = append(lines, probe.label+"："+sendText(probe.transition, policy))
	}
	return lines
}

// sendText 这种变化发不发、发哪一种：「发「触发」」/「不发」
func sendText(transition aiops.IncidentTransition, policy *database.NotifyPolicy) string {
	kind, sent := sentKind(transition, policy)
	if !sent {
		return "不发"
	}
	if a, _ := IncidentAlert(transition, policy); a.NeverEscalated {
		return "开立时告诉过人的发「" + template.KindText(wording.Of(wording.Default), kind) + "」，其余不发"
	}
	return "发「" + template.KindText(wording.Of(wording.Default), kind) + "」"
}

// flapText 警告级的事件 24 小时内第几次发生时发；一直不发时写「不发」
func flapText(policy *database.NotifyPolicy) string {
	for n := 1; n <= maxFlapProbe; n++ {
		probe := aiops.IncidentTransition{Kind: aiops.TransitionRecurred, ToState: aiops.StateWarning, Occurrences24h: n}
		if kind, sent := sentKind(probe, policy); sent {
			return fmt.Sprintf("24 小时内第 %d 次发生时发「%s」", n, template.KindText(wording.Of(wording.Default), kind))
		}
	}
	return "不发"
}

// sentKind 这次变化会不会发出一条通知、是哪一种：IncidentAlert 产出告警，结束类还要策略开着恢复通知
func sentKind(transition aiops.IncidentTransition, policy *database.NotifyPolicy) (alert.Kind, bool) {
	a, produced := IncidentAlert(transition, policy)
	if !produced || a.Quiet {
		return "", false
	}
	if a.Status == alert.StatusResolved && !policy.NotifyResolved {
		return "", false
	}
	return a.Kind, true
}
