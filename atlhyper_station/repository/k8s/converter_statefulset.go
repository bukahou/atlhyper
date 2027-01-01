// converter_statefulset.go StatefulSet → cluster.StatefulSet 与它的发布阶段。

package k8s

import (
	"time"

	"AtlHyper/model/cluster"

	appsv1 "k8s.io/api/apps/v1"
)

// =============================================================================
// StatefulSet 转换
// =============================================================================

// ConvertStatefulSet 转换 K8s StatefulSet 到 model/cluster（嵌套结构）
func ConvertStatefulSet(k8sSts *appsv1.StatefulSet) cluster.StatefulSet {
	now := time.Now()
	createdAt := k8sSts.CreationTimestamp.Time
	age := formatDuration(now.Sub(createdAt))

	replicas := int32(1)
	if k8sSts.Spec.Replicas != nil {
		replicas = *k8sSts.Spec.Replicas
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
		},

		// Spec
		Spec: convertStatefulSetSpec(k8sSts),

		// Template
		Template: convertPodTemplate(&k8sSts.Spec.Template.Spec),

		// Status
		Status: convertStatefulSetStatus(k8sSts),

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
		Replicas:            k8sSts.Spec.Replicas,
		ServiceName:         k8sSts.Spec.ServiceName,
		PodManagementPolicy: string(k8sSts.Spec.PodManagementPolicy),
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
		UpdatedReplicas:    k8sSts.Status.UpdatedReplicas,
		CurrentRevision:    k8sSts.Status.CurrentRevision,
		UpdateRevision:     k8sSts.Status.UpdateRevision,
	}

	return status
}
