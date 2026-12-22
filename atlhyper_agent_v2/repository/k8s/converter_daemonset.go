// converter_daemonset.go DaemonSet → cluster.DaemonSet 与它的发布阶段。

package k8s

import (
	"strings"
	"time"

	"AtlHyper/model_v3/cluster"

	appsv1 "k8s.io/api/apps/v1"
)

// =============================================================================
// DaemonSet 转换
// =============================================================================

// ConvertDaemonSet 转换 K8s DaemonSet 到 model_v3（嵌套结构）
func ConvertDaemonSet(k8sDs *appsv1.DaemonSet) cluster.DaemonSet {
	now := time.Now()
	createdAt := k8sDs.CreationTimestamp.Time
	age := formatDuration(now.Sub(createdAt))

	// 构建 selector 字符串
	selectorStr := ""
	if k8sDs.Spec.Selector != nil && len(k8sDs.Spec.Selector.MatchLabels) > 0 {
		pairs := make([]string, 0)
		for k, v := range k8sDs.Spec.Selector.MatchLabels {
			pairs = append(pairs, k+"="+v)
		}
		selectorStr = strings.Join(pairs, ",")
	}

	ds := cluster.DaemonSet{
		// Summary
		Summary: cluster.DaemonSetSummary{
			UID:                    string(k8sDs.UID),
			Generation:             k8sDs.Generation,
			Name:                   k8sDs.Name,
			Namespace:              k8sDs.Namespace,
			DesiredNumberScheduled: k8sDs.Status.DesiredNumberScheduled,
			CurrentNumberScheduled: k8sDs.Status.CurrentNumberScheduled,
			NumberReady:            k8sDs.Status.NumberReady,
			NumberAvailable:        k8sDs.Status.NumberAvailable,
			NumberUnavailable:      k8sDs.Status.NumberUnavailable,
			NumberMisscheduled:     k8sDs.Status.NumberMisscheduled,
			UpdatedNumberScheduled: k8sDs.Status.UpdatedNumberScheduled,
			CreatedAt:              createdAt,
			Age:                    age,
			Selector:               selectorStr,
		},

		// Spec
		Spec: convertDaemonSetSpec(k8sDs),

		// Template
		Template: convertPodTemplate(&k8sDs.Spec.Template.Spec),

		// Status
		Status: convertDaemonSetStatus(k8sDs),

		// Rollout
		Rollout: determineDaemonSetRollout(k8sDs),

		// 元数据
		Labels:        k8sDs.Labels,
		Annotations:   cluster.ReportableAnnotations(k8sDs.Annotations),
		FieldManagers: workloadManagersOf(k8sDs.ManagedFields),
	}

	return ds
}

// convertDaemonSetSpec 转换 DaemonSet Spec
func convertDaemonSetSpec(k8sDs *appsv1.DaemonSet) cluster.DaemonSetSpec {
	spec := cluster.DaemonSetSpec{
		MinReadySeconds:      k8sDs.Spec.MinReadySeconds,
		RevisionHistoryLimit: k8sDs.Spec.RevisionHistoryLimit,
	}

	// Update Strategy
	if k8sDs.Spec.UpdateStrategy.Type != "" {
		spec.UpdateStrategy = &cluster.UpdateStrategy{
			Type: string(k8sDs.Spec.UpdateStrategy.Type),
		}
		if k8sDs.Spec.UpdateStrategy.RollingUpdate != nil {
			if k8sDs.Spec.UpdateStrategy.RollingUpdate.MaxUnavailable != nil {
				spec.UpdateStrategy.MaxUnavailable = k8sDs.Spec.UpdateStrategy.RollingUpdate.MaxUnavailable.String()
			}
			if k8sDs.Spec.UpdateStrategy.RollingUpdate.MaxSurge != nil {
				spec.UpdateStrategy.MaxSurge = k8sDs.Spec.UpdateStrategy.RollingUpdate.MaxSurge.String()
			}
		}
	}

	// Selector
	if k8sDs.Spec.Selector != nil {
		spec.Selector = &cluster.LabelSelector{
			MatchLabels: k8sDs.Spec.Selector.MatchLabels,
		}
	}

	return spec
}

// convertDaemonSetStatus 转换 DaemonSet Status
func convertDaemonSetStatus(k8sDs *appsv1.DaemonSet) cluster.DaemonSetStatus {
	status := cluster.DaemonSetStatus{
		ObservedGeneration:     k8sDs.Status.ObservedGeneration,
		DesiredNumberScheduled: k8sDs.Status.DesiredNumberScheduled,
		CurrentNumberScheduled: k8sDs.Status.CurrentNumberScheduled,
		NumberReady:            k8sDs.Status.NumberReady,
		NumberAvailable:        k8sDs.Status.NumberAvailable,
		NumberUnavailable:      k8sDs.Status.NumberUnavailable,
		NumberMisscheduled:     k8sDs.Status.NumberMisscheduled,
		UpdatedNumberScheduled: k8sDs.Status.UpdatedNumberScheduled,
		CollisionCount:         k8sDs.Status.CollisionCount,
	}

	// Conditions
	for _, c := range k8sDs.Status.Conditions {
		status.Conditions = append(status.Conditions, cluster.WorkloadCondition{
			Type:               string(c.Type),
			Status:             string(c.Status),
			Reason:             c.Reason,
			Message:            c.Message,
			LastTransitionTime: c.LastTransitionTime.Format(time.RFC3339),
		})
	}

	return status
}

// determineDaemonSetRollout 判断 DaemonSet 发布状态
func determineDaemonSetRollout(k8sDs *appsv1.DaemonSet) *cluster.WorkloadRollout {
	rollout := &cluster.WorkloadRollout{
		Phase:  "Complete",
		Badges: make([]string, 0),
	}

	desired := k8sDs.Status.DesiredNumberScheduled

	// 判断状态
	if k8sDs.Status.UpdatedNumberScheduled < desired {
		rollout.Phase = "Progressing"
		rollout.Message = "Rolling update in progress"
		rollout.Badges = append(rollout.Badges, "Updating")
	} else if k8sDs.Status.NumberReady < desired {
		rollout.Phase = "Progressing"
		rollout.Message = "Waiting for pods to be ready"
		rollout.Badges = append(rollout.Badges, "Scaling")
	} else if k8sDs.Status.NumberReady == 0 && desired > 0 {
		rollout.Phase = "Degraded"
		rollout.Message = "No pods are ready"
	}

	if k8sDs.Status.NumberMisscheduled > 0 {
		rollout.Badges = append(rollout.Badges, "Misscheduled")
	}

	if k8sDs.Status.NumberUnavailable > 0 {
		rollout.Badges = append(rollout.Badges, "Unavailable")
	}

	return rollout
}
