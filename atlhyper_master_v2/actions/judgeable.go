package actions

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// 观察、改回去、重启后接手只认这一轮真采到的数据。要哪些数据只在这里定：
//   - 整份快照：读得到、不太旧（cluster.SnapshotStaleAfter）——Agent 停推后旧快照会留到离线清理，期间各类都不在 StaleKinds 里；
//   - 对象那一类工作负载这一轮采到了（与 TargetInSnapshot 核对对象时同一个 WorkloadsCollected）：在不在、滚没滚完、可用副本、现值都看它；
//   - 重启、内存超限：还要对象名下的 Pod 这一轮采到了（Deployment 的归属链还经过 ReplicaSet，见 OwnedPodsCollected）；
//   - 服务延迟 / 错误率：期满时经 Agent 现查，不看快照里的列表；
//   - 调副本的下发（重启后接手重发、改回去）：还要 HPA 一类这一轮采到了，判得了不归 HPA 管（见 takeoverOf）。
// 沿用上一轮的或留空的列表不能拿来判：对象可能其实在，副本数、模板与容器结束记录可能已经变了。别的类没采到不影响。

// judgeable 这份快照能不能拿来对方案的对象下结论、决定下不下发指令：读得到、不太旧、对象那一类这一轮采到了
func judgeable(snap *cluster.ClusterSnapshot, now time.Time, t model.PlanTarget) bool {
	return snap != nil && !snap.StaleAt(now) && snap.WorkloadsCollected(t.Kind)
}

// criterionCollected 这一条条件要用的快照数据这一轮采到了没有（对象那一类已由 judgeable 核过）：
// 采不到的这一条按读不到算（期满前等，期满后没数据）；别的条件照常判
func criterionCollected(snap *cluster.ClusterSnapshot, t model.PlanTarget, metric string) bool {
	return !readsTerminations[metric] || snap.OwnedPodsCollected(t.Kind)
}
