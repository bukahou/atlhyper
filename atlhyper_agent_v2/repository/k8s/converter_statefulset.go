// converter_statefulset.go StatefulSet → cluster.StatefulSet 与它的发布阶段。

package k8s

import (
	"strings"
	"time"

	"AtlHyper/model_v3/cluster"

	appsv1 "k8s.io/api/apps/v1"
)

// =============================================================================
// StatefulSet 转换
// =============================================================================

// ConvertStatefulSet 转换 K8s StatefulSet 到 model_v3（嵌套结构）
func ConvertStatefulSet(k8sSts *appsv1.StatefulSet) cluster.StatefulSet {
	now := time.Now()
	createdAt := k8sSts.CreationTimestamp.Time
	age := formatDuration(now.Sub(createdAt))

	replicas := int32(1)
	if k8sSts.Spec.Replicas != nil {
		replicas = *k8sSts.Spec.Replicas
	}

	// 构建 selector 字符串
	selectorStr := ""
	if k8sSts.Spec.Selector != nil && len(k8sSts.Spec.Selector.MatchLabels) > 0 {
		pairs := make([]string, 0)
		for k, v := range k8sSts.Spec.Selector.MatchLabels {
			pairs = append(pairs, k+"="+v)
		}
		selectorStr = strings.Join(pairs, ",")
	}

	sts := cluster.StatefulSet{
		// Summary
		Summary: cluster.StatefulSetSummary{
			UID:         string(k8sSts.UID),
			Generation:  k8sSts.Generation,
			Name:        k8sSts.Name,
			Namespace:   k8sSts.Namespace,
			Replicas:    replicas,
			Ready:       k8sSts.Status.ReadyReplicas,
			Current:     k8sSts.Status.CurrentReplicas,
			Updated:     k8sSts.Status.UpdatedReplicas,
			Available:   k8sSts.Status.AvailableReplicas,
			CreatedAt:   createdAt,
			Age:         age,
			ServiceName: k8sSts.Spec.ServiceName,
			Selector:    selectorStr,
		},

		// Spec
		Spec: convertStatefulSetSpec(k8sSts),

		// Template
		Template: convertPodTemplate(&k8sSts.Spec.Template.Spec),

		// Status
		Status: convertStatefulSetStatus(k8sSts),

		// Rollout
		Rollout: determineStatefulSetRollout(k8sSts),

		// 元数据
		Labels:        k8sSts.Labels,
		Annotations:   cluster.ReportableAnnotations(k8sSts.Annotations),
		FieldManagers: workloadManagersOf(k8sSts.ManagedFields),
	}

	return sts
}

// convertStatefulSetSpec 转换 StatefulSet Spec
func convertStatefulSetSpec(k8sSts *appsv1.StatefulSet) cluster.StatefulSetSpec {
	spec := cluster.StatefulSetSpec{
		Replicas:             k8sSts.Spec.Replicas,
		ServiceName:          k8sSts.Spec.ServiceName,
		PodManagementPolicy:  string(k8sSts.Spec.PodManagementPolicy),
		MinReadySeconds:      k8sSts.Spec.MinReadySeconds,
		RevisionHistoryLimit: k8sSts.Spec.RevisionHistoryLimit,
	}

	// Update Strategy
	if k8sSts.Spec.UpdateStrategy.Type != "" {
		spec.UpdateStrategy = &cluster.UpdateStrategy{
			Type: string(k8sSts.Spec.UpdateStrategy.Type),
		}
		if k8sSts.Spec.UpdateStrategy.RollingUpdate != nil {
			spec.UpdateStrategy.Partition = k8sSts.Spec.UpdateStrategy.RollingUpdate.Partition
			if k8sSts.Spec.UpdateStrategy.RollingUpdate.MaxUnavailable != nil {
				spec.UpdateStrategy.MaxUnavailable = k8sSts.Spec.UpdateStrategy.RollingUpdate.MaxUnavailable.String()
			}
		}
	}

	// Selector
	if k8sSts.Spec.Selector != nil {
		spec.Selector = &cluster.LabelSelector{
			MatchLabels: k8sSts.Spec.Selector.MatchLabels,
		}
	}

	// PVC Retention Policy
	if k8sSts.Spec.PersistentVolumeClaimRetentionPolicy != nil {
		spec.PersistentVolumeClaimRetentionPolicy = &cluster.PVCRetentionPolicy{
			WhenDeleted: string(k8sSts.Spec.PersistentVolumeClaimRetentionPolicy.WhenDeleted),
			WhenScaled:  string(k8sSts.Spec.PersistentVolumeClaimRetentionPolicy.WhenScaled),
		}
	}

	// Volume Claim Templates
	for _, pvc := range k8sSts.Spec.VolumeClaimTemplates {
		vct := cluster.VolumeClaimTemplate{
			Name: pvc.Name,
		}
		for _, am := range pvc.Spec.AccessModes {
			vct.AccessModes = append(vct.AccessModes, string(am))
		}
		if pvc.Spec.StorageClassName != nil {
			vct.StorageClass = *pvc.Spec.StorageClassName
		}
		if pvc.Spec.Resources.Requests != nil {
			if storage, ok := pvc.Spec.Resources.Requests["storage"]; ok {
				vct.Storage = storage.String()
			}
		}
		spec.VolumeClaimTemplates = append(spec.VolumeClaimTemplates, vct)
	}

	return spec
}

// convertStatefulSetStatus 转换 StatefulSet Status
func convertStatefulSetStatus(k8sSts *appsv1.StatefulSet) cluster.StatefulSetStatus {
	status := cluster.StatefulSetStatus{
		ObservedGeneration: k8sSts.Status.ObservedGeneration,
		Replicas:           k8sSts.Status.Replicas,
		ReadyReplicas:      k8sSts.Status.ReadyReplicas,
		CurrentReplicas:    k8sSts.Status.CurrentReplicas,
		UpdatedReplicas:    k8sSts.Status.UpdatedReplicas,
		AvailableReplicas:  k8sSts.Status.AvailableReplicas,
		CurrentRevision:    k8sSts.Status.CurrentRevision,
		UpdateRevision:     k8sSts.Status.UpdateRevision,
		CollisionCount:     k8sSts.Status.CollisionCount,
	}

	// Conditions
	for _, c := range k8sSts.Status.Conditions {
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

// determineStatefulSetRollout 判断 StatefulSet 发布状态
func determineStatefulSetRollout(k8sSts *appsv1.StatefulSet) *cluster.WorkloadRollout {
	rollout := &cluster.WorkloadRollout{
		Phase:  "Complete",
		Badges: make([]string, 0),
	}

	replicas := int32(1)
	if k8sSts.Spec.Replicas != nil {
		replicas = *k8sSts.Spec.Replicas
	}

	// 判断状态
	if k8sSts.Status.UpdatedReplicas < replicas {
		rollout.Phase = "Progressing"
		rollout.Message = "Rolling update in progress"
		rollout.Badges = append(rollout.Badges, "Updating")
	} else if k8sSts.Status.ReadyReplicas < replicas {
		rollout.Phase = "Progressing"
		rollout.Message = "Waiting for pods to be ready"
		rollout.Badges = append(rollout.Badges, "Scaling")
	} else if k8sSts.Status.ReadyReplicas == 0 && replicas > 0 {
		rollout.Phase = "Degraded"
		rollout.Message = "No pods are ready"
	}

	if k8sSts.Status.CurrentRevision != k8sSts.Status.UpdateRevision {
		rollout.Badges = append(rollout.Badges, "NewRevision")
	}

	return rollout
}
