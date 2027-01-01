// converter_namespace.go Namespace → cluster.Namespace。

package k8s

import (
	"time"

	"AtlHyper/model/cluster"

	corev1 "k8s.io/api/core/v1"
)

// =============================================================================
// Namespace 转换
// =============================================================================

// ConvertNamespace 转换 K8s Namespace 到 model/cluster
//
// 转换基本信息和状态，Resources 字段将在
// snapshotService.calculateNamespaceResources 中填充。
func ConvertNamespace(k8sNs *corev1.Namespace) cluster.Namespace {
	now := time.Now()
	createdAt := k8sNs.CreationTimestamp.Time
	age := formatDuration(now.Sub(createdAt))

	ns := cluster.Namespace{
		Summary: cluster.NamespaceSummary{
			Name:      k8sNs.Name,
			CreatedAt: k8sNs.CreationTimestamp.Format(time.RFC3339),
			Age:       age,
		},
		Status: cluster.NamespaceStatus{
			Phase: string(k8sNs.Status.Phase),
		},
		Labels:      k8sNs.Labels,
		Annotations: cluster.ReportableAnnotations(k8sNs.Annotations),
	}

	return ns
}
