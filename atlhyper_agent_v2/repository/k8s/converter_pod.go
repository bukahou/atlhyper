// converter_pod.go Pod → cluster.Pod：概况、调度、条件、存储卷；容器一级的在 converter_pod_container.go。

package k8s

import (
	"strconv"
	"time"

	"AtlHyper/atlhyper_agent_v2/sdk"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"

	corev1 "k8s.io/api/core/v1"
)

// =============================================================================
// Pod 转换
// =============================================================================

// ConvertPod 转换 K8s Pod 到 model_v3（嵌套结构）
func ConvertPod(k8sPod *corev1.Pod) cluster.Pod {
	now := time.Now()
	createdAt := k8sPod.CreationTimestamp.Time
	age := formatDuration(now.Sub(createdAt))

	// 获取 Owner
	var ownerKind, ownerName string
	if len(k8sPod.OwnerReferences) > 0 {
		owner := k8sPod.OwnerReferences[0]
		ownerKind = owner.Kind
		ownerName = owner.Name
	}

	// 容器状态（用于合并 spec 和 status）；容器名在主容器与初始化容器之间不重复
	statuses := make(map[string]corev1.ContainerStatus)
	for _, cs := range k8sPod.Status.ContainerStatuses {
		statuses[cs.Name] = cs
	}
	for _, cs := range k8sPod.Status.InitContainerStatuses {
		statuses[cs.Name] = cs
	}
	running, setup := splitContainers(&k8sPod.Spec)

	// 计算 ready 字符串和总重启次数
	readyContainers := 0
	var totalRestarts int32
	for i := range running {
		cs := statuses[running[i].Name]
		if cs.Ready {
			readyContainers++
		}
		totalRestarts += cs.RestartCount
	}
	readyStr := ""
	if len(running) > 0 {
		readyStr = strconv.Itoa(readyContainers) + "/" + strconv.Itoa(len(running))
	}

	// 获取 PodIPs
	var podIPs []string
	for _, ip := range k8sPod.Status.PodIPs {
		podIPs = append(podIPs, ip.IP)
	}

	// 获取状态原因和消息
	reason := ""
	message := ""
	for _, cond := range k8sPod.Status.Conditions {
		if cond.Type == corev1.PodReady && cond.Status != corev1.ConditionTrue {
			reason = cond.Reason
			message = cond.Message
			break
		}
	}
	// 如果 Pod 处于 Pending/Failed，尝试从 ContainerStatuses 获取原因
	// 优先取业务容器的异常原因，只有找不到时才回退到 sidecar
	if k8sPod.Status.Phase == corev1.PodPending || k8sPod.Status.Phase == corev1.PodFailed {
		var sidecarReason, sidecarMessage string
		for _, cs := range k8sPod.Status.ContainerStatuses {
			r, m := "", ""
			if cs.State.Waiting != nil && cs.State.Waiting.Reason != "" {
				r, m = cs.State.Waiting.Reason, cs.State.Waiting.Message
			} else if cs.State.Terminated != nil && cs.State.Terminated.Reason != "" {
				r, m = cs.State.Terminated.Reason, cs.State.Terminated.Message
			}
			if r == "" {
				continue
			}
			if !model_v3.IsSidecarContainer(cs.Name) {
				reason, message = r, m
				break
			}
			if sidecarReason == "" {
				sidecarReason, sidecarMessage = r, m
			}
		}
		if reason == "" && sidecarReason != "" {
			reason, message = sidecarReason, sidecarMessage
		}
		if reason == podInitializing {
			if r, m := blockingSidecar(running, statuses); r != "" {
				reason, message = r, m
			}
		}
	}

	pod := cluster.Pod{
		// Summary
		Summary: cluster.PodSummary{
			Name:      k8sPod.Name,
			Namespace: k8sPod.Namespace,
			NodeName:  k8sPod.Spec.NodeName,
			OwnerKind: ownerKind,
			OwnerName: ownerName,
			CreatedAt: createdAt,
			Age:       age,
		},

		// Spec
		Spec: cluster.PodSpec{
			RestartPolicy:      string(k8sPod.Spec.RestartPolicy),
			ServiceAccountName: k8sPod.Spec.ServiceAccountName,
			NodeSelector:       k8sPod.Spec.NodeSelector,
			DNSPolicy:          string(k8sPod.Spec.DNSPolicy),
			HostNetwork:        k8sPod.Spec.HostNetwork,
		},

		// Status
		Status: cluster.PodStatus{
			Phase:    string(k8sPod.Status.Phase),
			Ready:    readyStr,
			Restarts: totalRestarts,
			QoSClass: string(k8sPod.Status.QOSClass),
			PodIP:    k8sPod.Status.PodIP,
			PodIPs:   podIPs,
			HostIP:   k8sPod.Status.HostIP,
			Reason:   reason,
			Message:  message,
		},

		// Labels & Annotations
		Labels:      k8sPod.Labels,
		Annotations: cluster.ReportableAnnotations(k8sPod.Annotations),
	}

	// 正在被删除：deletionTimestamp 是宽限期到期的时刻，连同宽限秒数一起带给主控（指针复制一份，不与 K8s 对象共用）
	if k8sPod.DeletionTimestamp != nil {
		deadline := k8sPod.DeletionTimestamp.Time
		pod.Summary.DeletionTimestamp = &deadline
		if g := k8sPod.DeletionGracePeriodSeconds; g != nil {
			grace := *g
			pod.Summary.DeletionGracePeriodSeconds = &grace
		}
	}

	// Spec 补充字段
	if k8sPod.Spec.RuntimeClassName != nil {
		pod.Spec.RuntimeClassName = *k8sPod.Spec.RuntimeClassName
	}
	if k8sPod.Spec.PriorityClassName != "" {
		pod.Spec.PriorityClassName = k8sPod.Spec.PriorityClassName
	}
	if k8sPod.Spec.TerminationGracePeriodSeconds != nil {
		pod.Spec.TerminationGracePeriodSeconds = k8sPod.Spec.TerminationGracePeriodSeconds
	}

	// ImagePullSecrets
	for _, secret := range k8sPod.Spec.ImagePullSecrets {
		pod.Spec.ImagePullSecrets = append(pod.Spec.ImagePullSecrets, secret.Name)
	}

	// Tolerations
	for _, t := range k8sPod.Spec.Tolerations {
		tol := cluster.Toleration{
			Key:      t.Key,
			Operator: string(t.Operator),
			Value:    t.Value,
			Effect:   string(t.Effect),
		}
		if t.TolerationSeconds != nil {
			tol.TolerationSeconds = t.TolerationSeconds
		}
		pod.Spec.Tolerations = append(pod.Spec.Tolerations, tol)
	}

	// Affinity
	if k8sPod.Spec.Affinity != nil {
		pod.Spec.Affinity = &cluster.Affinity{}
		if k8sPod.Spec.Affinity.NodeAffinity != nil {
			pod.Spec.Affinity.NodeAffinity = "已配置"
		}
		if k8sPod.Spec.Affinity.PodAffinity != nil {
			pod.Spec.Affinity.PodAffinity = "已配置"
		}
		if k8sPod.Spec.Affinity.PodAntiAffinity != nil {
			pod.Spec.Affinity.PodAntiAffinity = "已配置"
		}
	}

	// Conditions
	for _, cond := range k8sPod.Status.Conditions {
		pod.Status.Conditions = append(pod.Status.Conditions, cluster.PodCondition{
			Type:               string(cond.Type),
			Status:             string(cond.Status),
			Reason:             cond.Reason,
			Message:            cond.Message,
			LastTransitionTime: cond.LastTransitionTime.Format(time.RFC3339),
		})
	}

	// Volumes
	for _, vol := range k8sPod.Spec.Volumes {
		v := cluster.VolumeSpec{Name: vol.Name}
		switch {
		case vol.ConfigMap != nil:
			v.Type = "ConfigMap"
			v.Source = vol.ConfigMap.Name
		case vol.Secret != nil:
			v.Type = "Secret"
			v.Source = vol.Secret.SecretName
		case vol.EmptyDir != nil:
			v.Type = "EmptyDir"
		case vol.PersistentVolumeClaim != nil:
			v.Type = "PVC"
			v.Source = vol.PersistentVolumeClaim.ClaimName
		case vol.HostPath != nil:
			v.Type = "HostPath"
			v.Source = vol.HostPath.Path
		case vol.Projected != nil:
			v.Type = "Projected"
		case vol.DownwardAPI != nil:
			v.Type = "DownwardAPI"
		default:
			v.Type = "Other"
		}
		pod.Volumes = append(pod.Volumes, v)
	}

	// Containers（合并 spec 和 status）
	for i := range running {
		c := convertPodContainer(&running[i], statuses[running[i].Name])
		c.Sidecar = sdk.IsSidecar(&running[i])
		pod.Containers = append(pod.Containers, c)
	}

	// Init Containers
	for i := range setup {
		pod.InitContainers = append(pod.InitContainers, convertPodContainer(&setup[i], statuses[setup[i].Name]))
	}

	return pod
}
