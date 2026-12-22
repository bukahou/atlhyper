package aiops

import "AtlHyper/atlhyper_master_v2/database"

// 事件恢复后再出问题算不算同一起（IncidentDetail.RecurRule）
const (
	// RecurRuleReopen 恢复后稳定满 model.IncidentRecurWithinSeconds 再出问题另开一起，不到算这一起的复发
	RecurRuleReopen = "reopen"
	// RecurRuleSame 再出问题一直记在这一起（只到过警告的风险状态机事件；「反复」按这一起的复发次数数）
	RecurRuleSame = "same"
	// RecurRuleExpected 现在按计划内的中断算的：确认恢复就关闭（观察期为 0，见 ObservationPeriodOf；维护时段里的最早到时段结束时），再出问题另开一起
	RecurRuleExpected = "expected"
)

// RecurRuleOf 推进事件时用的规则（风险状态机、告警条件与自带检测都按它判要不要另开）：告警条件与自带检测开的（过线立即升级）、
// 风险状态机开的升级到过「事件中」的 → reopen；风险状态机开的只到过警告的 → same
func RecurRuleOf(source string, reachedIncident bool) string {
	if source == database.IncidentSourceDetected && !reachedIncident {
		return RecurRuleSame
	}
	return RecurRuleReopen
}

// RecurRule 这起事件适用的规则（升级到过「事件中」= 库里记着首次升级的时刻，与重启后恢复状态机进度同一个口径）
func (inc Incident) RecurRule() string {
	if inc.IsExpected() {
		return RecurRuleExpected
	}
	return RecurRuleOf(inc.Source, inc.EscalatedAt != nil)
}
