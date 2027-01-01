// converter_volume.go PersistentVolume 与 PersistentVolumeClaim → cluster.PersistentVolume / cluster.PersistentVolumeClaim。

package k8s

import (
	"AtlHyper/model/cluster"

	corev1 "k8s.io/api/core/v1"
)

// =============================================================================
// PV/PVC 转换
// =============================================================================

// ConvertPersistentVolume 转换 K8s PV 到 model/cluster
func ConvertPersistentVolume(k8sPv *corev1.PersistentVolume) cluster.PersistentVolume {
	pv := cluster.PersistentVolume{
		CommonMeta: buildCommonMeta(
			string(k8sPv.UID),
			k8sPv.Name,
			"",
			"PersistentVolume",
			k8sPv.Labels,
			k8sPv.CreationTimestamp.Time,
		),
		Capacity:         k8sPv.Spec.Capacity.Storage().String(),
		Phase:            string(k8sPv.Status.Phase),
		StorageClass:     k8sPv.Spec.StorageClassName,
		ReclaimPolicy:    string(k8sPv.Spec.PersistentVolumeReclaimPolicy),
		VolumeSourceType: detectVolumeSourceType(k8sPv.Spec.PersistentVolumeSource),
	}

	// ClaimRef
	if k8sPv.Spec.ClaimRef != nil {
		pv.ClaimRefName = k8sPv.Spec.ClaimRef.Name
		pv.ClaimRefNS = k8sPv.Spec.ClaimRef.Namespace
	}

	for _, mode := range k8sPv.Spec.AccessModes {
		pv.AccessModes = append(pv.AccessModes, string(mode))
	}

	return pv
}

// detectVolumeSourceType 检测 PV 卷来源类型
func detectVolumeSourceType(src corev1.PersistentVolumeSource) string {
	switch {
	case src.HostPath != nil:
		return "HostPath"
	case src.NFS != nil:
		return "NFS"
	case src.CSI != nil:
		return "CSI"
	case src.Local != nil:
		return cluster.VolumeSourceLocal
	case src.AWSElasticBlockStore != nil:
		return "AWSElasticBlockStore"
	case src.GCEPersistentDisk != nil:
		return "GCEPersistentDisk"
	case src.AzureDisk != nil:
		return "AzureDisk"
	case src.AzureFile != nil:
		return "AzureFile"
	case src.CephFS != nil:
		return "CephFS"
	case src.FC != nil:
		return "FC"
	case src.ISCSI != nil:
		return "iSCSI"
	case src.RBD != nil:
		return "RBD"
	default:
		return "Unknown"
	}
}

// ConvertPersistentVolumeClaim 转换 K8s PVC 到 model/cluster
func ConvertPersistentVolumeClaim(k8sPvc *corev1.PersistentVolumeClaim) cluster.PersistentVolumeClaim {
	pvc := cluster.PersistentVolumeClaim{
		CommonMeta: buildCommonMeta(
			string(k8sPvc.UID),
			k8sPvc.Name,
			k8sPvc.Namespace,
			"PersistentVolumeClaim",
			k8sPvc.Labels,
			k8sPvc.CreationTimestamp.Time,
		),
		Phase:      string(k8sPvc.Status.Phase),
		VolumeName: k8sPvc.Spec.VolumeName,
	}

	if k8sPvc.Spec.StorageClassName != nil {
		pvc.StorageClass = *k8sPvc.Spec.StorageClassName
	}

	if req, ok := k8sPvc.Spec.Resources.Requests[corev1.ResourceStorage]; ok {
		pvc.RequestedCapacity = req.String()
	}
	if cap, ok := k8sPvc.Status.Capacity[corev1.ResourceStorage]; ok {
		pvc.ActualCapacity = cap.String()
	}

	// VolumeMode
	if k8sPvc.Spec.VolumeMode != nil {
		pvc.VolumeMode = string(*k8sPvc.Spec.VolumeMode)
	}

	for _, mode := range k8sPvc.Spec.AccessModes {
		pvc.AccessModes = append(pvc.AccessModes, string(mode))
	}

	return pvc
}
