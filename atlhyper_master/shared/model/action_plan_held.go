package model

// 白名单里的方案没有自动执行的原因（事件时间线 plan_auto_held 的说明代码）；要的几项没齐时为空串，缺的几项另列
const (
	PlanHeldQuotaUsed      = "quota_used"      // 一份报告最多自己执行几条，名额已经给了另一条（那一条没执行成的也算）
	PlanHeldBeforeRecovery = "before_recovery" // 依据是事件恢复之前查的，又出问题后才补建
	PlanHeldHPAManaged     = "hpa_managed"     // 调副本数而对象归 HPA 管，改了会被改回
	PlanHeldArgoManaged    = "argo_managed"    // 归开了自动同步或自动纠偏的 Argo CD 管，改了会被改回
	PlanHeldTargetBusy     = "target_busy"     // 同一对象上已有方案在执行或观察
	PlanHeldTargetMissing  = "target_missing"  // 集群最新快照里找不到对象或容器
	PlanHeldTargetReplaced = "target_replaced" // 对象已被删掉重建
	PlanHeldSuperseded     = "superseded"      // 来源的调查已被更新的调查取代，方案作废
	PlanHeldExpired        = "expired"         // 事件已关闭，方案作废
	PlanHeldMoved          = "plan_state"      // 方案刚被别人批准或作废了
	PlanHeldError          = "error"           // 核对或写入时出错
	// 下面三道只拦自动执行，人批准照旧
	PlanHeldSystemNamespace = "system_namespace" // 对象在系统命名空间或 AtlHyper 自己的命名空间里
	PlanHeldScaleToZero     = "scale_to_zero"    // 要把副本调到 0
	PlanHeldUnrelated       = "unrelated_target" // 后端自己的记录里，对象与调查的那起事件没有关系
	// PlanHeldResultPending 指令没能下发，失败暂时写不进库、之后补记：只写进审计，不进事件时间线
	PlanHeldResultPending = "plan_result_pending"
)

// PlanHeldReasons 全部原因（规格的枚举与页面的说法按它）
var PlanHeldReasons = []string{PlanHeldQuotaUsed, PlanHeldBeforeRecovery, PlanHeldHPAManaged, PlanHeldArgoManaged, PlanHeldTargetBusy, PlanHeldTargetMissing, PlanHeldTargetReplaced,
	PlanHeldSuperseded, PlanHeldExpired, PlanHeldMoved, PlanHeldError, PlanHeldSystemNamespace, PlanHeldScaleToZero, PlanHeldUnrelated}

// planHeldTexts 原因写成短句（给模型看；页面按码取中日文）
var planHeldTexts = map[string]string{
	PlanHeldQuotaUsed:      "一份调查报告最多自己执行一条，名额已经给了另一条，这一条留在待批准",
	PlanHeldBeforeRecovery: "依据的调查是事件恢复之前做的，又出问题后才补建，留在待批准",
	PlanHeldHPAManaged:     "对象归 HPA 管，调的副本数会被改回，留在待批准",
	PlanHeldArgoManaged:    "对象归开了自动同步或自动纠偏的 Argo CD 管，改了会被改回，留在待批准",
	PlanHeldTargetBusy:     "同一对象上已有方案在执行或观察，留在待批准",
	PlanHeldTargetMissing:  "集群最新快照里找不到对象或容器，留在待批准",
	PlanHeldTargetReplaced: "对象已被删掉重建，不是方案当初看的那一个，留在待批准",
	PlanHeldSuperseded:     "来源的调查已被更新的调查取代，方案作废",
	PlanHeldExpired:        "事件已关闭，方案作废",
	PlanHeldMoved:          "方案刚被别人批准或作废了",
	PlanHeldError:          "核对或写入时出错，留在待批准",

	PlanHeldSystemNamespace: "对象在系统命名空间或 AtlHyper 自己的命名空间里，那里一律不自动动手，留在待批准",
	PlanHeldScaleToZero:     "要把副本调到 0，一律不自动做，留在待批准",
	PlanHeldUnrelated:       "对象与调查的这起事件没有记录上的关系（不是主体、成员、受影响的对象，也不在依赖链上），留在待批准",
}

// PlanHeldText 没有自动执行的原因：代码对应的一句；没有代码时是缺的几项
func PlanHeldText(code string, gaps []PlanNeedGap) string {
	if code == "" {
		return "缺 " + PlanNeedGapsText(gaps) + "，留在待批准"
	}
	if t, ok := planHeldTexts[code]; ok {
		return t
	}
	return "原因未登记"
}
