// snapshot_counts.go 从采到的资源汇总出的数：每个命名空间的资源数、用量与配额，每个节点跑着几个 Pod。

package snapshot

import (
	"math"
	"strconv"

	"AtlHyper/model_v3/cluster"
)

// calculateNamespaceResources 给每个命名空间数出有几个 Pod，并把它的 ResourceQuota、LimitRange 挂上去
func (s *snapshotService) calculateNamespaceResources(snapshot *cluster.ClusterSnapshot) {
	byName := make(map[string]*cluster.Namespace, len(snapshot.Namespaces))
	for i := range snapshot.Namespaces {
		ns := &snapshot.Namespaces[i]
		ns.Resources, ns.Quotas, ns.LimitRanges = cluster.NamespaceResources{}, nil, nil
		byName[ns.GetName()] = ns
	}
	for i := range snapshot.Pods {
		if ns := byName[snapshot.Pods[i].GetNamespace()]; ns != nil {
			ns.Resources.Pods++
		}
	}
	for _, rq := range snapshot.ResourceQuotas {
		if ns := byName[rq.Namespace]; ns != nil {
			ns.Quotas = append(ns.Quotas, rq)
		}
	}
	for _, lr := range snapshot.LimitRanges {
		if ns := byName[lr.Namespace]; ns != nil {
			ns.LimitRanges = append(ns.LimitRanges, lr)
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
