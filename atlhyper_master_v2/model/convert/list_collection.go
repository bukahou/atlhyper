package convert

import (
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// resourceStaleKinds 小写的 K8s 类型（资源页、命名空间抽屉里的 kind）→ 这一类在快照里的采集器类别名
var resourceStaleKinds = map[string]string{
	"deployment": cluster.StaleKindDeployments, "statefulset": cluster.StaleKindStatefulSets, "daemonset": cluster.StaleKindDaemonSets,
	"job": cluster.StaleKindJobs, "cronjob": cluster.StaleKindCronJobs, "hpa": cluster.StaleKindHPAs, "pod": cluster.StaleKindPods,
	"service": cluster.StaleKindServices, "gateway": cluster.StaleKindGateways, "httproute": cluster.StaleKindHTTPRoutes,
	"ingress": cluster.StaleKindIngresses, "networkpolicy": cluster.StaleKindNetworkPolicies,
	"persistentvolume": cluster.StaleKindPersistentVolumes, "persistentvolumeclaim": cluster.StaleKindPersistentVolumeClaims,
	"configmap": cluster.StaleKindConfigMaps, "secret": cluster.StaleKindSecrets, "serviceaccount": cluster.StaleKindServiceAccounts,
	"resourcequota": cluster.StaleKindResourceQuotas, "limitrange": cluster.StaleKindLimitRanges, "namespace": cluster.StaleKindNamespaces,
	"event": cluster.StaleKindEvents,
}

// StaleKindOf 小写的 K8s 类型在快照里的采集器类别名；不认识的类型为空串
func StaleKindOf(kind string) string { return resourceStaleKinds[kind] }

// KindCollectionOf 同 ListCollectionOf，类型用小写的 K8s 类型（如 deployment、persistentvolumeclaim）
func KindCollectionOf(snap *cluster.ClusterSnapshot, kind string, now time.Time) model.ListCollection {
	return ListCollectionOf(snap, StaleKindOf(kind), now)
}

// ListCollectionOf 一类资源（staleKind 是采集器的类别名，见 cluster.StaleKind*）在这份快照里到 now 为止的采集情况。
// 各类资源列表、交给模型的清单都经这一个函数，判断在 cluster.CollectionOf
func ListCollectionOf(snap *cluster.ClusterSnapshot, staleKind string, now time.Time) model.ListCollection {
	return listCollection(snap.CollectionOf(staleKind, now))
}

// collectionRank 越大越差：没采到 > 沿用上次 > 采到
var collectionRank = map[string]int{cluster.CollectionCollected: 0, cluster.CollectionReused: 1, cluster.CollectionNotCollected: 2}

// RelatedCollectionOf 详情里一节关联资源（工作负载的 Pod、「谁在用」等）这一轮采没采到：这一节从哪几类数出来，
// 就逐类按 CollectionOf 判（与列表同一个判断），取最差的那一类；同样差的取最后一次采到更早的（不知道的算最早）
func RelatedCollectionOf(snap *cluster.ClusterSnapshot, now time.Time, staleKinds ...string) model.ListCollection {
	var worst cluster.KindCollection
	for i, k := range staleKinds {
		c := snap.CollectionOf(k, now)
		if i == 0 || worseCollection(c, worst) {
			worst = c
		}
	}
	return listCollection(worst)
}

func worseCollection(a, b cluster.KindCollection) bool {
	ra, rb := collectionRank[a.State], collectionRank[b.State]
	if ra != rb {
		return ra > rb
	}
	return ra > 0 && !b.LastSuccessAt.IsZero() && (a.LastSuccessAt.IsZero() || a.LastSuccessAt.Before(b.LastSuccessAt))
}

func listCollection(c cluster.KindCollection) model.ListCollection {
	out := model.ListCollection{State: c.State}
	if !c.LastSuccessAt.IsZero() {
		at := c.LastSuccessAt.UTC().Truncate(time.Second).Format(time.RFC3339)
		out.LastSuccessAt = &at
	}
	if c.Reason != "" {
		reason := c.Reason
		out.Reason = &reason
	}
	return out
}
