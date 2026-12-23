package source

import (
	"fmt"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
)

// escalatedSummary 升级那一句：什么问题；比平时差的写现在多少、平时多少、已经多久，其余写峰值风险
func escalatedSummary(transition aiops.IncidentTransition, peakRisk int) string {
	lasting := fmt.Sprintf("风险持续偏高，已升级为事件（峰值风险 %d）", peakRisk)
	p := transition.Problem
	if p == nil {
		return lasting
	}
	if p.Rollout != nil {
		return aiops.ProblemLabel(p.Signal, "") + "：" + p.Rollout.Words(transition.At)
	}
	if p.Usual != nil {
		lasting = p.Usual.LastingWords(transition.At)
	}
	if k := transition.MemoryKill; k != nil && p.Reason == aiops.ReasonOOMKilled {
		lasting = k.Words()
	}
	return aiops.ProblemLabel(p.Signal, p.Reason) + "，" + lasting
}

// noteToldOnce 发布卡住、旧版本还在接请求：等发布的人处理，告诉过一次就够，不隔几个小时催一次
func noteToldOnce(details map[string]string, p *aiops.IncidentProblem) {
	if p.Rollout == nil {
		return
	}
	details[alert.DetailOnce] = ""
	if p.Rollout.OldServing {
		details[alert.DetailOnce] = p.Signal
	}
}
