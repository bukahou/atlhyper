// cluster.Pod → model.PodItem / model.PodDetail 转换函数
package convert

import (
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
	"AtlHyper/model/kube"
)

// PodItem 转换为列表项（扁平）
func PodItem(src *cluster.Pod, replaced cluster.ReplacedPods) model.PodItem {
	deployment := inferDeployment(src)
	cpuText := CPUUsageText(src.Status.CPUUsage)
	if cpuText == "" {
		cpuText = "-"
	}
	memText := MemoryUsageText(src.Status.MemoryUsage)
	if memText == "" {
		memText = "-"
	}

	return model.PodItem{
		Name:         src.Summary.Name,
		Namespace:    src.Summary.Namespace,
		Deployment:   deployment,
		Ready:        src.Status.Ready,
		Phase:        src.Status.Phase,
		StatusLevel:  PodShownLevel(src, replaced),
		StatusReason: PodStatusReason(src),
		Restarts:     src.Status.Restarts,
		CPUText:      cpuText,
		MemoryText:   memText,
		StartTime:    src.Summary.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		Node:         src.Summary.NodeName,
		Age:          src.Summary.Age,
		Usage:        PodUsage(src),
	}
}

// PodUsage 用量占上限的百分比：每个容器都设了上限、且有用量读数时才算（Pod 清单、Pod 抽屉、服务详情的「自己的资源」同一个算法）
func PodUsage(src *cluster.Pod) model.PodUsage {
	var cpuLimit, memLimit int64
	cpuAll, memAll := len(src.Containers) > 0, len(src.Containers) > 0
	for _, c := range src.Containers {
		cl, _ := kube.ParseCPU(c.Limits["cpu"]) // 没写与认不出都是 0：总上限不知道，不算占比
		ml, _ := kube.ParseMemory(c.Limits["memory"])
		cpuAll = cpuAll && cl > 0
		memAll = memAll && ml > 0
		cpuLimit += cl
		memLimit += ml
	}
	out := model.PodUsage{}
	if used, ok := kube.ParseCPU(src.Status.CPUUsage); ok && cpuAll && src.Status.CPUUsage != "" {
		v := ratioPct(used, cpuLimit)
		out.CPULimitPct = &v
	}
	if used, ok := kube.ParseMemory(src.Status.MemoryUsage); ok && memAll && src.Status.MemoryUsage != "" {
		v := ratioPct(used, memLimit)
		out.MemoryLimitPct, out.MemoryTone = &v, podMemoryTone(v)
	}
	return out
}

// Pod 内存用到上限的百分之几要看一眼、马上要满：满了会被系统强制结束，比节点的告警线（model.ResourceWarnPct）早一些
const (
	podMemoryWarnPct = 75.0
	podMemoryCritPct = 90.0
)

func podMemoryTone(pct float64) model.Tone {
	switch {
	case pct >= podMemoryCritPct:
		return model.ToneCrit
	case pct >= podMemoryWarnPct:
		return model.ToneWarn
	}
	return ""
}

func ratioPct(part, whole int64) float64 {
	return float64(int64(float64(part)/float64(whole)*1000+0.5)) / 10
}

// PodItems 转换多个 Pod 为列表项
func PodItems(src []cluster.Pod, replaced cluster.ReplacedPods) []model.PodItem {
	if src == nil {
		return []model.PodItem{}
	}
	result := make([]model.PodItem, len(src))
	for i := range src {
		result[i] = PodItem(&src[i], replaced)
	}
	return result
}

// inferDeployment 从 Pod 的 Owner 推断 Deployment 名称
func inferDeployment(pod *cluster.Pod) string {
	if pod.Summary.OwnerKind == "ReplicaSet" && pod.Summary.OwnerName != "" {
		// ReplicaSet 命名: deployment-name-hash
		parts := strings.Split(pod.Summary.OwnerName, "-")
		if len(parts) > 1 {
			return strings.Join(parts[:len(parts)-1], "-")
		}
		return pod.Summary.OwnerName
	}
	if pod.Summary.OwnerKind == "Deployment" && pod.Summary.OwnerName != "" {
		return pod.Summary.OwnerName
	}
	if pod.Labels != nil {
		if app, ok := pod.Labels["app"]; ok {
			return app
		}
		if app, ok := pod.Labels["app.kubernetes.io/name"]; ok {
			return app
		}
	}
	return ""
}
