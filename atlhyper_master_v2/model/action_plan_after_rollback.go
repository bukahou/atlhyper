package model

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

// afterRollbackWhy 改回后没法判的原因
var afterRollbackWhy = map[string]string{
	PlanCodeLeftTooLong:      "那一段主控没有在看（停了很久，或还原了那时候的备份）",
	PlanCodeNoData:           "一直没拿到能拿来判断的新数据",
	PlanCodeTargetReplaced:   "对象又被删掉重建了",
	PlanCodeTargetMissing:    "对象不在了",
	PlanCodeControllerBehind: "K8s 一直没处理到改回去的设定",
	PlanCodePodsRebuilt:      "Pod 又重建过，重启 / 内存超限的记录看不全",
	PlanCodeTooFewRequests:   "请求太少",
	PlanCodeChangedElsewhere: "对象的设定又被改过，或又有别的方案在动它",
}

// PlanAfterRollbackText 改回去之后那一步的说明代码写成一句（给模型看、写进通知）
func PlanAfterRollbackText(code string) string {
	switch code {
	case PlanCodeRollbackRecovered:
		return "改回后又盯了一段，恢复了"
	case PlanCodeRollbackNotRecovered:
		return "改回后又盯了一段，还没恢复"
	}
	why, ok := afterRollbackWhy[code]
	if !ok {
		why = "原因未登记"
	}
	return "改回后没法判断恢复没有：" + why
}
