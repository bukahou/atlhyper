// converter_daemonset.go DaemonSet → cluster.DaemonSet 与它的发布阶段。

package k8s

import (
	"time"

	"AtlHyper/model/cluster"

	appsv1 "k8s.io/api/apps/v1"
)

// =============================================================================
// DaemonSet 转换
// =============================================================================

// ConvertDaemonSet 转换 K8s DaemonSet 到 model/cluster（嵌套结构）
func ConvertDaemonSet(k8sDs *appsv1.DaemonSet) cluster.DaemonSet {
	now := time.Now()
	createdAt := k8sDs.CreationTimestamp.Time
	age := formatDuration(now.Sub(createdAt))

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
		},

		// Spec
		Spec: convertDaemonSetSpec(k8sDs),

		// Template
		Template: convertPodTemplate(&k8sDs.Spec.Template.Spec),

		// Status
		Status: convertDaemonSetStatus(k8sDs),

		// 元数据
		Labels:        k8sDs.Labels,
		Annotations:   cluster.ReportableAnnotations(k8sDs.Annotations),
		FieldManagers: workloadManagersOf(k8sDs.ManagedFields),
	}

	return ds
}

// convertDaemonSetSpec 转换 DaemonSet Spec
func convertDaemonSetSpec(k8sDs *appsv1.DaemonSet) cluster.DaemonSetSpec {
	spec := cluster.DaemonSetSpec{}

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

	return spec
}

// convertDaemonSetStatus 转换 DaemonSet Status
func convertDaemonSetStatus(k8sDs *appsv1.DaemonSet) cluster.DaemonSetStatus {
	status := cluster.DaemonSetStatus{
		ObservedGeneration:     k8sDs.Status.ObservedGeneration,
		DesiredNumberScheduled: k8sDs.Status.DesiredNumberScheduled,
		NumberAvailable:        k8sDs.Status.NumberAvailable,
		UpdatedNumberScheduled: k8sDs.Status.UpdatedNumberScheduled,
	}

	return status
}
