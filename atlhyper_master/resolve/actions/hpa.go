package actions

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// HPAFor 改动的对象归不归 HPA 管、这个改动会不会被 HPA 改回（方案与资源页的操作弹窗共用这一个判断）：
// HPA 每 15 秒按指标重算一次副本数，手动调的数会被改回（调到最少以下的下一轮就改回，调高的一般过了缩容稳定期改回）；
// 只有调副本数受影响。不是调副本数、不归 HPA 管、或快照里的 HPA 不可用（旧版 Agent 不带）时为 nil。
// 这一轮没采到 HPA 时用沿用的上一次（方案与弹窗上的提示）；下发前的核对见 takeoverOf：沿用的、采集失败的、没带的都判不了「不归它管」
func HPAFor(snap *cluster.ClusterSnapshot, c model.PlanChange) *model.PlanHPA {
	if snap == nil || c.Kind != model.ChangeScale {
		return nil
	}
	h := snap.HPAFor(c.Target.Kind, c.Target.Namespace, c.Target.Name)
	if h == nil {
		return nil
	}
	return &model.PlanHPA{Name: h.Name, MinReplicas: h.MinReplicas, MaxReplicas: h.MaxReplicas,
		CurrentReplicas: h.CurrentReplicas, DesiredReplicas: h.DesiredReplicas}
}
