package model

import (
	"AtlHyper/atlhyper_master_v2/aiops"
)

// PlanTakenOver 对象被谁、在什么时候接管了（定义在 aiops：事件时间线里方案那几条也带它）
type PlanTakenOver = aiops.PlanTakenOver

// 接管的几种（PlanTakenOver.Kind）
const (
	PlanTakenByWriter   = "writer"   // 别的客户端改过同一个字段（By = managedFields 里的管理者名，At = 它写的时刻）
	PlanTakenByCommand  = "command"  // AtlHyper 另一条指令改过同一个字段（By = 指令号，At = 指令建立的时刻）
	PlanTakenByReplaced = "replaced" // 对象被删掉、又建了同名的（At = 新对象的创建时刻）
	PlanTakenByHPA      = "hpa"      // 归这个 HPA 管（By = HPA 名）
	PlanTakenByArgo     = "argo"     // 归这个 Argo 应用管，开了自动同步或自动纠偏（By = 应用名）
	// PlanTakenByArgoUnknown 归这个 Argo 应用管，但读不到、读到的不是最新的、或分不清是哪一个应用：同步策略认不准，按归它管
	PlanTakenByArgoUnknown = "argo_unknown"
)

// PlanTakenKinds 全部几种（规格的枚举与它一致）
var PlanTakenKinds = []string{PlanTakenByWriter, PlanTakenByCommand, PlanTakenByReplaced, PlanTakenByHPA, PlanTakenByArgo, PlanTakenByArgoUnknown}

// PlanTakenOverText 写成一句（给模型看、写进通知）；at 是已写成当地时刻的 At，不知道时为空串。nil 为空串
func PlanTakenOverText(t *PlanTakenOver, at string) string {
	if t == nil {
		return ""
	}
	when := ""
	if at != "" {
		when = "在 " + at + " "
	}
	switch t.Kind {
	case PlanTakenByWriter:
		return t.By + " " + when + "改过同一个字段"
	case PlanTakenByCommand:
		return "AtlHyper 的另一条指令 " + t.By + " " + when + "改过同一个字段"
	case PlanTakenByReplaced:
		return "对象" + when + "被删掉重建"
	case PlanTakenByHPA:
		return "归 HPA " + t.By + " 管"
	case PlanTakenByArgo:
		return "归 Argo 应用 " + t.By + " 管（自动同步或自动纠偏）"
	case PlanTakenByArgoUnknown:
		return "归 Argo 应用 " + t.By + " 管，同步策略认不准，按归它管"
	}
	return "接管的原因未登记"
}
