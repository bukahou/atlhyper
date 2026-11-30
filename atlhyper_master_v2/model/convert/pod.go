// atlhyper_master_v2/model/convert/pod.go
// cluster.Pod → model.PodItem / model.PodDetail 转换函数
package convert

import (
	"strings"

	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

// PodItem 转换为列表项（扁平）
func PodItem(src *cluster.Pod) model.PodItem {
	deployment := inferDeployment(src)
	cpuText := src.Status.CPUUsage
	if cpuText == "" {
		cpuText = "-"
	}
	memText := src.Status.MemoryUsage
	if memText == "" {
		memText = "-"
	}

	return model.PodItem{
		Name:         src.Summary.Name,
		Namespace:    src.Summary.Namespace,
		Deployment:   deployment,
		Ready:        src.Status.Ready,
		Phase:        src.Status.Phase,
		StatusLevel:  podStatusLevel(src),
		StatusReason: failingContainerReason(src),
		Restarts:     src.Status.Restarts,
		CPUText:      cpuText,
		MemoryText:   memText,
		StartTime:    src.Summary.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		Node:         src.Summary.NodeName,
		Age:          src.Summary.Age,
		Usage:        podUsage(src),
	}
}

// podUsage 用量占上限的百分比：每个容器都设了上限、且有用量读数时才算
func podUsage(src *cluster.Pod) model.PodUsage {
	var cpuLimit, memLimit int64
	cpuAll, memAll := len(src.Containers) > 0, len(src.Containers) > 0
	for _, c := range src.Containers {
		cl, ml := model_v3.ParseCPU(c.Limits["cpu"]), model_v3.ParseMemory(c.Limits["memory"])
		cpuAll = cpuAll && cl > 0
		memAll = memAll && ml > 0
		cpuLimit += cl
		memLimit += ml
	}
	out := model.PodUsage{}
	if cpuAll && src.Status.CPUUsage != "" {
		v := ratioPct(model_v3.ParseCPU(src.Status.CPUUsage), cpuLimit)
		out.CPULimitPct = &v
	}
	if memAll && src.Status.MemoryUsage != "" {
		v := ratioPct(model_v3.ParseMemory(src.Status.MemoryUsage), memLimit)
		out.MemoryLimitPct = &v
	}
	return out
}

func ratioPct(part, whole int64) float64 {
	return float64(int64(float64(part)/float64(whole)*1000+0.5)) / 10
}

// PodItems 转换多个 Pod 为列表项
func PodItems(src []cluster.Pod) []model.PodItem {
	if src == nil {
		return []model.PodItem{}
	}
	result := make([]model.PodItem, len(src))
	for i := range src {
		result[i] = PodItem(&src[i])
	}
	return result
}

// PodDetail 转换为详情（扁平）
func PodDetail(src *cluster.Pod) model.PodDetail {
	controller := ""
	if src.Summary.OwnerKind != "" && src.Summary.OwnerName != "" {
		controller = src.Summary.OwnerKind + "/" + src.Summary.OwnerName
	}

	containers := make([]model.PodContainerResponse, len(src.Containers))
	for i, c := range src.Containers {
		containers[i] = convertPodContainer(c)
	}

	var volumes []model.PodVolumeResponse
	for _, v := range src.Volumes {
		volumes = append(volumes, model.PodVolumeResponse{
			Name:        v.Name,
			Type:        v.Type,
			SourceBrief: v.Source,
		})
	}

	return model.PodDetail{
		Name:        src.Summary.Name,
		Namespace:   src.Summary.Namespace,
		Controller:  controller,
		Phase:       src.Status.Phase,
		StatusLevel: podStatusLevel(src),
		Ready:       src.Status.Ready,
		Restarts:    src.Status.Restarts,
		StartTime:   src.Summary.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		Age:         src.Summary.Age,
		Node:        src.Summary.NodeName,
		PodIP:       src.Status.PodIP,
		HostIP:      src.Status.HostIP,
		QoSClass:    src.Status.QoSClass,
		Reason:      src.Status.Reason,
		Message:     src.Status.Message,

		RestartPolicy:                 src.Spec.RestartPolicy,
		PriorityClassName:             src.Spec.PriorityClassName,
		RuntimeClassName:              src.Spec.RuntimeClassName,
		TerminationGracePeriodSeconds: src.Spec.TerminationGracePeriodSeconds,
		Tolerations:                   src.Spec.Tolerations,
		Affinity:                      src.Spec.Affinity,
		NodeSelector:                  src.Spec.NodeSelector,

		HostNetwork:        src.Spec.HostNetwork,
		PodIPs:             src.Status.PodIPs,
		DNSPolicy:          src.Spec.DNSPolicy,
		ServiceAccountName: src.Spec.ServiceAccountName,

		CPUUsage: src.Status.CPUUsage,
		MemUsage: src.Status.MemoryUsage,

		Containers: containers,
		Volumes:    volumes,
	}
}

func convertPodContainer(c cluster.PodContainerDetail) model.PodContainerResponse {
	return model.PodContainerResponse{
		Name:                 c.Name,
		Image:                c.Image,
		ImagePullPolicy:      c.ImagePullPolicy,
		Ports:                c.Ports,
		Envs:                 c.Envs,
		VolumeMounts:         c.VolumeMounts,
		Requests:             c.Requests,
		Limits:               c.Limits,
		ReadinessProbe:       c.ReadinessProbe,
		LivenessProbe:        c.LivenessProbe,
		StartupProbe:         c.StartupProbe,
		State:                c.State,
		StateReason:          c.StateReason,
		StateLevel:           containerStateLevel(&c),
		RestartCount:         c.RestartCount,
		LastTerminatedReason: c.LastTerminationReason,
	}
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
