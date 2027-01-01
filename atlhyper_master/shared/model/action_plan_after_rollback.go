package model

import "AtlHyper/atlhyper_master/shared/wording"

// 改回去之后再盯一段（与观察期同一套成功条件、同样长）的结果（ActionPlan.AfterRollback）；没改回过、升级前就已改回的为空串
const (
	PlanAfterRollbackWatching     = "watching"      // 还在盯
	PlanAfterRollbackRecovered    = "recovered"     // 恢复了
	PlanAfterRollbackNotRecovered = "not_recovered" // 还没恢复
	PlanAfterRollbackUnjudged     = "unjudged"      // 没法判（原因在那一步的说明代码）
)

// 改回去之后下结论的那一步（状态仍是已改回）的说明代码；没法判的用原因本身的代码（no_data、changed_elsewhere……）
const (
	PlanCodeRollbackRecovered    = "rollback_recovered"
	PlanCodeRollbackNotRecovered = "rollback_not_recovered"
)

// PlanAfterRollbackText 改回去之后那一步的说明代码写成一句（给模型看）
func PlanAfterRollbackText(code string) string {
	return PlanAfterRollbackTextIn(wording.Of(wording.Default), code)
}

// PlanAfterRollbackTextIn 同 PlanAfterRollbackText，用一种语言写（通知）
func PlanAfterRollbackTextIn(c *wording.Copy, code string) string {
	if text, ok := c.Words.AfterRollback[code]; ok {
		return text
	}
	why, ok := c.Words.AfterRollbackWhy[code]
	if !ok {
		why = c.Words.AfterRollbackElse
	}
	return wording.Fill(c.Words.AfterRollbackNo, "why", why)
}
