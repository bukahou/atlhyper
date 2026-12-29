// active_keys.go 快照里现在还在的实体键。

package core

import (
	"slices"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/cluster"
)

// isK8sOnlyEntity 只由 K8s 资源决定在不在的实体（Pod、节点、Job、定时任务）
func isK8sOnlyEntity(entityKey string) bool {
	_, entityType, _ := aiops.SplitEntityKey(entityKey)
	switch entityType {
	case "pod", "node", "job", "cronjob":
		return true
	}
	return false
}

// listsMissing 服务、入口、日志这几路里，这一轮有没有哪一路一份都没有（没查到，也没有上一份可沿用）：列表空着不等于它们都不在了
func listsMissing(otel *cluster.OTelSnapshot) bool {
	return slices.ContainsFunc(otel.StaleSignals, func(k cluster.StaleKind) bool {
		return k.Unavailable && (k.Kind == cluster.OTelSignalAPMServices || k.Kind == cluster.OTelSignalIngressSLO || k.Kind == cluster.OTelSignalLogs)
	})
}

// extractActiveEntityKeys 从快照中提取当前所有活跃实体的 entityKey 集合；
// K8s Service 按 names 换成它并到的链路名实体（与依赖图同一拼法），服务闲着时链路名实体也一直在
func extractActiveEntityKeys(snap *cluster.ClusterSnapshot, otel *cluster.OTelSnapshot, names aiops.ServiceEntityNames) map[string]bool {
	keys := make(map[string]bool, len(snap.Pods)+len(snap.Nodes)+len(snap.Services))
	svcKeys := aiops.ServiceKeyIndexOf(otel) // 服务实体键带环境，与依赖图同一认法（correlator.BuildFromSnapshot）

	for i := range snap.Pods {
		pod := &snap.Pods[i]
		keys[aiops.EntityKey(pod.Summary.Namespace, "pod", pod.Summary.Name)] = true
	}
	for i := range snap.Nodes {
		node := &snap.Nodes[i]
		keys[aiops.EntityKey(aiops.ClusterScope, "node", node.GetName())] = true
	}
	for i := range snap.Services {
		svc := &snap.Services[i]
		keys[svcKeys.K8sServiceKey(names, svc.Summary.Namespace, svc.Summary.Name)] = true
	}
	for i := range snap.Ingresses {
		ing := &snap.Ingresses[i]
		keys[aiops.EntityKey(ing.Summary.Namespace, "ingress", ing.Summary.Name)] = true
	}
	for i := range snap.Jobs {
		keys[aiops.EntityKey(snap.Jobs[i].Namespace, "job", snap.Jobs[i].Name)] = true
	}
	for i := range snap.CronJobs {
		keys[aiops.EntityKey(snap.CronJobs[i].Namespace, "cronjob", snap.CronJobs[i].Name)] = true
	}
	if otel != nil {
		for _, ing := range otel.SLOIngress {
			keys[aiops.IngressEntityKey(ing.ServiceKey)] = true
		}
		// Enhanced: APM 服务实体
		for _, svc := range otel.APMServices {
			keys[aiops.ServiceKey(svc.Namespace, svc.Name, svc.Environment)] = true
		}
		// Enhanced: logs 虚拟实体 + 有错误日志的服务实体（与 APM 服务同一拼法；
		// 只靠日志露面的服务不登记就会每轮被当成已消失，基线永远停在冷启动）
		if otel.LogsSummary != nil {
			keys[aiops.EntityKey(aiops.ClusterScope, "logs", "global")] = true
			for _, se := range otel.LogsSummary.ServiceErrors {
				keys[svcKeys.ResolveReported(se.Namespace, se.Service, se.Environment).Key()] = true
			}
		}
	}
	return keys
}
