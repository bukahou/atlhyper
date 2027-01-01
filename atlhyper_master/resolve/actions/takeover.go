package actions

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// 下发前核对对象是不是已被会把改动改走的控制器接管：HPA（只影响调副本）、开了自动同步或自动纠偏的 Argo CD。
// 批准、重启后接手重发、第一次改回去、接着改回去都走 takeoverOf 这一处，由真正下发指令的那一步自己核对。

// takeover 对象归谁管
type takeover int

const (
	takeoverNone takeover = iota // 不归它们管，可以下发
	takeoverArgo                 // 归开了自动同步或自动纠偏的 Argo CD 管
	takeoverHPA                  // 调副本而对象归 HPA 管
	// takeoverArgoUnknown 归 Argo CD 管（或可能归它管）而认不准会不会改回：读不到应用、这一轮没采到（策略可能已经变了）、
	// 几个应用同名。自动的动作按归它管停下；人批准的照常放行（卡片上写明）
	takeoverArgoUnknown
	// takeoverUnknown 调副本而 HPA 一类这一轮没真采到（沿用上一次、采集失败已留空、Agent 没带）：判不了归不归 HPA 管，按没数据处理
	takeoverUnknown
)

// takeoverOf 改动 c 现在能不能下发（snap 已由调用方按 judgeable 核过）。
// 沿用的上一次里写着归 HPA 管也按归它管停下：那是对象被接管过的证据，只会让下发更小心
func takeoverOf(snap *cluster.ClusterSnapshot, c model.PlanChange) takeover {
	if snap == nil {
		if c.Kind == model.ChangeScale {
			return takeoverUnknown
		}
		return takeoverNone
	}
	switch a := argoOf(snap, c); {
	case a != nil && a.Blocked:
		return takeoverArgo
	case a != nil && len(a.GitEdits) > 0 && (!a.PolicyKnown || !snap.ArgoAppsCollected()), a == nil && maybeArgo(snap, c):
		return takeoverArgoUnknown
	}
	if c.Kind != model.ChangeScale {
		return takeoverNone
	}
	if HPAFor(snap, c) != nil {
		return takeoverHPA
	}
	if !snap.HPAsCollected() {
		return takeoverUnknown
	}
	return takeoverNone
}

// maybeArgo 对象带着实例标签、快照里没有这个应用，而应用这一轮没采到：可能归 Argo CD 管（采到了的按没有同名应用、不归它管）。
// 重启不改清单，不算
func maybeArgo(snap *cluster.ClusterSnapshot, c model.PlanChange) bool {
	w := findWorkload(snap, c.Target.Kind, c.Target.Namespace, c.Target.Name)
	return w != nil && c.Kind != model.ChangeRestart && w.labels[cluster.ArgoInstanceLabel] != "" && !snap.ArgoAppsCollected()
}

// managed 已被接管（不论 Argo CD 还是 HPA；归不归 Argo CD 管认不准的按归它管）
func (t takeover) managed() bool {
	return t == takeoverArgo || t == takeoverArgoUnknown || t == takeoverHPA
}
