package baseline

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// notReadyMetrics 「没就绪 / 不在运行」这一类的指标：Pod 正在被删除时它们的原因就是删除
var notReadyMetrics = map[string]bool{"not_ready_containers": true, "is_running": true}

// MarkPodDeletion 正在被删除的 Pod 上的异常写明原因：「没就绪 / 不在运行」（含容器没就绪）的原因改成 Pod 正在被删除，
// 别的原因照旧；这个 Pod 的异常都附上删除的情况（发起时刻、宽限、到期时刻）。
// 只改原因与附注，是否异常与分数不动：卡在关闭的那段时间确实少了一个副本，事件照开，只是原因要写对
func MarkPodDeletion(results []*aiops.AnomalyResult, snap *cluster.ClusterSnapshot) {
	if snap == nil {
		return
	}
	deleting := make(map[string]cluster.PodDeletion)
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if d, ok := p.Deletion(); ok {
			deleting[aiops.EntityKey(p.Summary.Namespace, "pod", p.Summary.Name)] = d
		}
	}
	if len(deleting) == 0 {
		return
	}
	for _, r := range results {
		d, ok := deleting[r.EntityKey]
		if !ok || !r.IsAnomaly {
			continue
		}
		if notReadyMetrics[r.MetricName] || (r.MetricName == "container_anomaly" && r.Reason == "NotReady") {
			r.Reason = aiops.ReasonPodTerminating
		}
		r.Note = aiops.DescribePodDeletion(d)
	}
}
