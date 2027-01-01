// converter_replicaset.go ReplicaSet → cluster.ReplicaSet。

package k8s

import (
	"AtlHyper/model/cluster"

	appsv1 "k8s.io/api/apps/v1"
)

// =============================================================================
// ReplicaSet 转换
// =============================================================================

// ConvertReplicaSet 转换 K8s ReplicaSet 到 model/cluster
func ConvertReplicaSet(k8sRs *appsv1.ReplicaSet) cluster.ReplicaSet {
	rs := cluster.ReplicaSet{
		CommonMeta: buildCommonMeta(
			string(k8sRs.UID),
			k8sRs.Name,
			k8sRs.Namespace,
			"ReplicaSet",
			k8sRs.Labels,
			k8sRs.CreationTimestamp.Time,
		),
		Replicas:          *k8sRs.Spec.Replicas,
		ReadyReplicas:     k8sRs.Status.ReadyReplicas,
		AvailableReplicas: k8sRs.Status.AvailableReplicas,
	}

	// 设置 Owner
	if len(k8sRs.OwnerReferences) > 0 {
		owner := k8sRs.OwnerReferences[0]
		rs.OwnerKind = owner.Kind
		rs.OwnerName = owner.Name
	}

	if k8sRs.Spec.Selector != nil {
		rs.Selector = k8sRs.Spec.Selector.MatchLabels
	}
	rs.Revision = k8sRs.Annotations["deployment.kubernetes.io/revision"]
	if cs := k8sRs.Spec.Template.Spec.Containers; len(cs) > 0 {
		rs.Image = cs[0].Image
	}
	for _, c := range sidecarsOf(&k8sRs.Spec.Template.Spec) {
		if rs.SidecarImages == nil {
			rs.SidecarImages = map[string]string{}
		}
		rs.SidecarImages[c.Name] = c.Image
	}

	return rs
}
