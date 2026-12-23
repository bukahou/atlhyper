package baseline

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/cluster"
)

// deploymentInfo Deployment 不可用比例信息
type deploymentInfo struct {
	namespace        string
	name             string
	unavailableRatio float64
}

// extractDeploymentImpact Deployment 影响比例异常
// 当 Deployment 不可用比例 >= 50% 时，为该 Deployment 下的不健康 Pod 注入信号
func extractDeploymentImpact(snap *cluster.ClusterSnapshot, now int64) []*aiops.AnomalyResult {
	starting := startingPods(snap, time.Unix(now, 0))
	rsMap := buildRSToDeploymentMap(snap, starting)
	if len(rsMap) == 0 {
		return nil
	}

	var results []*aiops.AnomalyResult
	replaced := replacedPods(snap)
	for i := range snap.Pods {
		pod := &snap.Pods[i]
		if pod.Summary.OwnerKind != "ReplicaSet" {
			continue
		}
		// 没就绪就是这里的「不健康」：滚动更新中被替换的、还在起的 Pod 不算
		if podKey := pod.Summary.Namespace + "/" + pod.Summary.Name; !isPodUnhealthy(pod) || replaced[podKey] || starting[podKey] {
			continue
		}

		lookupKey := pod.Summary.Namespace + "/" + pod.Summary.OwnerName
		info, ok := rsMap[lookupKey]
		if !ok {
			continue
		}

		score := deploymentImpactScore(info.unavailableRatio)
		if score == 0 {
			continue
		}

		key := aiops.EntityKey(pod.Summary.Namespace, "pod", pod.Summary.Name)
		results = append(results, &aiops.AnomalyResult{
			EntityKey:    key,
			MetricName:   "deployment_impact",
			CurrentValue: info.unavailableRatio,
			Baseline:     0,
			Deviation:    info.unavailableRatio * 10,
			Score:        score,
			IsAnomaly:    true,
			DetectedAt:   now,
			Detail:       fmt.Sprintf("Deployment %s/%s 不可用 %.0f%%", info.namespace, info.name, info.unavailableRatio*100),
		})
	}
	return results
}

// buildRSToDeploymentMap 构建 "namespace/rsName" -> deploymentInfo 映射
// 通过 snapshot.ReplicaSets 的 OwnerKind/OwnerName 反向关联 Deployment。还在起的 Pod（starting，startingPods 给出的）不算不可用
func buildRSToDeploymentMap(snap *cluster.ClusterSnapshot, starting map[string]bool) map[string]*deploymentInfo {
	startingIn := map[string]int32{} // 「命名空间/ReplicaSet」→ 几个
	for i := range snap.Pods {
		if p := &snap.Pods[i].Summary; starting[p.Namespace+"/"+p.Name] {
			startingIn[p.Namespace+"/"+p.OwnerName]++
		}
	}
	startingOf := map[string]int32{}
	for i := range snap.ReplicaSets {
		if rs := &snap.ReplicaSets[i]; rs.OwnerKind == "Deployment" {
			startingOf[rs.Namespace+"/"+rs.OwnerName] += startingIn[rs.Namespace+"/"+rs.Name]
		}
	}
	// Step 1: 索引 Deployment → deploymentInfo（按 namespace/name）
	depMap := make(map[string]*deploymentInfo, len(snap.Deployments))
	for i := range snap.Deployments {
		dep := &snap.Deployments[i]
		if dep.Summary.Replicas <= 0 {
			continue
		}
		depKey := dep.Summary.Namespace + "/" + dep.Summary.Name
		ratio := float64(max(dep.Summary.Replicas-dep.Summary.Ready-startingOf[depKey], 0)) / float64(dep.Summary.Replicas)
		depMap[depKey] = &deploymentInfo{
			namespace:        dep.Summary.Namespace,
			name:             dep.Summary.Name,
			unavailableRatio: ratio,
		}
	}

	// Step 2: 从 ReplicaSet 的 OwnerKind/OwnerName 反向关联 Deployment
	rsMap := make(map[string]*deploymentInfo)
	for i := range snap.ReplicaSets {
		rs := &snap.ReplicaSets[i]
		if rs.OwnerKind != "Deployment" {
			continue
		}
		parentKey := rs.Namespace + "/" + rs.OwnerName
		if info, ok := depMap[parentKey]; ok {
			rsKey := rs.Namespace + "/" + rs.Name
			rsMap[rsKey] = info
		}
	}
	return rsMap
}

// isPodUnhealthy 至少一个容器 Ready=false
func isPodUnhealthy(pod *cluster.Pod) bool {
	for j := range pod.Containers {
		if !pod.Containers[j].Ready {
			return true
		}
	}
	return false
}

// deploymentImpactScore 不可用比例 → 风险分数
// ratio >= 0.75 → 0.95, >= 0.50 → 0.80, < 0.50 → 0（不注入）
func deploymentImpactScore(ratio float64) float64 {
	switch {
	case ratio >= 0.75:
		return 0.95
	case ratio >= 0.50:
		return 0.80
	default:
		return 0
	}
}
