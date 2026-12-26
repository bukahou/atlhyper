// snapshot_counts.go 从采到的资源汇总出的数：每个命名空间的资源数、用量与配额，每个节点跑着几个 Pod。

package snapshot

import (
	"math"
	"strconv"

	"AtlHyper/model_v3/cluster"
)

// calculateNamespaceResources 统计每个 Namespace 的资源数量
//
// 遍历快照中的所有资源，按 Namespace 分组统计，
// 然后更新 Namespaces 列表中每个 Namespace 的 Resources 字段。
// 同时关联 ResourceQuotas 和 LimitRanges 到对应的 Namespace。
func (s *snapshotService) calculateNamespaceResources(snapshot *cluster.ClusterSnapshot) {
	// 初始化统计 map
	type nsStats struct {
		pods, podsRunning, podsPending, podsFailed, podsSucceeded int
		deployments, statefulSets, daemonSets, replicaSets        int
		jobs, cronJobs                                            int
		services, ingresses, networkPolicies                      int
		configMaps, secrets, serviceAccounts                      int
		pvcs                                                      int
		quotas                                                    []cluster.ResourceQuota
		limitRanges                                               []cluster.LimitRange
	}
	statsByNs := make(map[string]*nsStats)

	// 确保所有 Namespace 都有初始化的统计
	for _, ns := range snapshot.Namespaces {
		statsByNs[ns.GetName()] = &nsStats{}
	}

	// 统计 Pods
	for _, pod := range snapshot.Pods {
		ns := pod.GetNamespace()
		if stats, ok := statsByNs[ns]; ok {
			stats.pods++
			switch pod.Status.Phase {
			case "Running":
				stats.podsRunning++
			case "Pending":
				stats.podsPending++
			case "Failed":
				stats.podsFailed++
			case "Succeeded":
				stats.podsSucceeded++
			}
		}
	}

	// 统计 Deployments
	for _, d := range snapshot.Deployments {
		if stats, ok := statsByNs[d.GetNamespace()]; ok {
			stats.deployments++
		}
	}

	// 统计 StatefulSets
	for _, ss := range snapshot.StatefulSets {
		if stats, ok := statsByNs[ss.GetNamespace()]; ok {
			stats.statefulSets++
		}
	}

	// 统计 DaemonSets
	for _, ds := range snapshot.DaemonSets {
		if stats, ok := statsByNs[ds.GetNamespace()]; ok {
			stats.daemonSets++
		}
	}

	// 统计 ReplicaSets
	for _, rs := range snapshot.ReplicaSets {
		if stats, ok := statsByNs[rs.Namespace]; ok {
			stats.replicaSets++
		}
	}

	// 统计 Jobs
	for _, j := range snapshot.Jobs {
		if stats, ok := statsByNs[j.Namespace]; ok {
			stats.jobs++
		}
	}

	// 统计 CronJobs
	for _, cj := range snapshot.CronJobs {
		if stats, ok := statsByNs[cj.Namespace]; ok {
			stats.cronJobs++
		}
	}

	// 统计 Services
	for _, svc := range snapshot.Services {
		if stats, ok := statsByNs[svc.GetNamespace()]; ok {
			stats.services++
		}
	}

	// 统计 Ingresses
	for _, ing := range snapshot.Ingresses {
		if stats, ok := statsByNs[ing.GetNamespace()]; ok {
			stats.ingresses++
		}
	}

	// 统计 NetworkPolicies
	for _, np := range snapshot.NetworkPolicies {
		if stats, ok := statsByNs[np.Namespace]; ok {
			stats.networkPolicies++
		}
	}

	// 统计 ConfigMaps
	for _, cm := range snapshot.ConfigMaps {
		if stats, ok := statsByNs[cm.Namespace]; ok {
			stats.configMaps++
		}
	}

	// 统计 Secrets
	for _, sec := range snapshot.Secrets {
		if stats, ok := statsByNs[sec.Namespace]; ok {
			stats.secrets++
		}
	}

	// 统计 ServiceAccounts
	for _, sa := range snapshot.ServiceAccounts {
		if stats, ok := statsByNs[sa.Namespace]; ok {
			stats.serviceAccounts++
		}
	}

	// 统计 PVCs
	for _, pvc := range snapshot.PersistentVolumeClaims {
		if stats, ok := statsByNs[pvc.Namespace]; ok {
			stats.pvcs++
		}
	}

	// 关联 ResourceQuotas
	for _, rq := range snapshot.ResourceQuotas {
		if stats, ok := statsByNs[rq.Namespace]; ok {
			stats.quotas = append(stats.quotas, rq)
		}
	}

	// 关联 LimitRanges
	for _, lr := range snapshot.LimitRanges {
		if stats, ok := statsByNs[lr.Namespace]; ok {
			stats.limitRanges = append(stats.limitRanges, lr)
		}
	}

	// 更新 Namespace 的 Resources 字段
	for i := range snapshot.Namespaces {
		nsName := snapshot.Namespaces[i].GetName()
		if stats, ok := statsByNs[nsName]; ok {
			snapshot.Namespaces[i].Resources = cluster.NamespaceResources{
				Pods:            stats.pods,
				PodsRunning:     stats.podsRunning,
				PodsPending:     stats.podsPending,
				PodsFailed:      stats.podsFailed,
				PodsSucceeded:   stats.podsSucceeded,
				Deployments:     stats.deployments,
				StatefulSets:    stats.statefulSets,
				DaemonSets:      stats.daemonSets,
				ReplicaSets:     stats.replicaSets,
				Jobs:            stats.jobs,
				CronJobs:        stats.cronJobs,
				Services:        stats.services,
				Ingresses:       stats.ingresses,
				NetworkPolicies: stats.networkPolicies,
				ConfigMaps:      stats.configMaps,
				Secrets:         stats.secrets,
				ServiceAccounts: stats.serviceAccounts,
				PVCs:            stats.pvcs,
			}
			snapshot.Namespaces[i].Quotas = stats.quotas
			snapshot.Namespaces[i].LimitRanges = stats.limitRanges
		}
	}
}

// enrichNodePodCount 补全每个 Node 的 Pod 使用量统计
// 需在 Nodes 和 Pods 都采集完成后调用
func enrichNodePodCount(snapshot *cluster.ClusterSnapshot) {
	// 统计每个 Node 上的 Pod 数量
	podCountByNode := make(map[string]int, len(snapshot.Nodes))
	for i := range snapshot.Pods {
		nodeName := snapshot.Pods[i].Summary.NodeName
		if nodeName != "" {
			podCountByNode[nodeName]++
		}
	}

	for i := range snapshot.Nodes {
		node := &snapshot.Nodes[i]
		if node.Metrics == nil {
			continue
		}

		podCount := podCountByNode[node.GetName()]
		podsCapacity := 0
		if v := node.Allocatable.Pods; v != "" {
			podsCapacity, _ = strconv.Atoi(v)
		}
		if podsCapacity == 0 {
			if v := node.Capacity.Pods; v != "" {
				podsCapacity, _ = strconv.Atoi(v)
			}
		}

		var utilPct float64
		if podsCapacity > 0 {
			utilPct = math.Round(float64(podCount)/float64(podsCapacity)*10000) / 100
		}
		node.Metrics.Pods = cluster.PodCountMetric{
			Used:     podCount,
			Capacity: podsCapacity,
			UtilPct:  utilPct,
		}
	}
}
