// converter_service.go Service → cluster.Service。

package k8s

import (
	"AtlHyper/model/cluster"

	corev1 "k8s.io/api/core/v1"
)

// =============================================================================
// Service 转换
// =============================================================================

// ConvertService 转换 K8s Service 到 model/cluster（嵌套结构）
func ConvertService(k8sSvc *corev1.Service) cluster.Service {
	svcType := string(k8sSvc.Spec.Type)
	if svcType == "" {
		svcType = "ClusterIP"
	}

	svc := cluster.Service{
		// Summary
		Summary: cluster.ServiceSummary{
			Name:         k8sSvc.Name,
			Namespace:    k8sSvc.Namespace,
			Type:         svcType,
			CreatedAt:    k8sSvc.CreationTimestamp.Time,
			ClusterIP:    k8sSvc.Spec.ClusterIP,
			ExternalName: k8sSvc.Spec.ExternalName,
		},

		// Spec
		Spec: convertServiceSpec(k8sSvc),

		// Selector
		Selector: k8sSvc.Spec.Selector,

		// Network
		Network: convertServiceNetwork(k8sSvc),

		// 元数据
		Labels:      k8sSvc.Labels,
		Annotations: cluster.ReportableAnnotations(k8sSvc.Annotations),
	}

	// 端口
	for _, p := range k8sSvc.Spec.Ports {
		svc.Ports = append(svc.Ports, cluster.ServicePort{
			Name:       p.Name,
			Protocol:   string(p.Protocol),
			Port:       p.Port,
			TargetPort: p.TargetPort.String(),
			NodePort:   p.NodePort,
		})
	}

	return svc
}

// convertServiceSpec 转换 Service Spec
func convertServiceSpec(k8sSvc *corev1.Service) cluster.ServiceSpec {
	spec := cluster.ServiceSpec{
		Type:            string(k8sSvc.Spec.Type),
		SessionAffinity: string(k8sSvc.Spec.SessionAffinity),
		ExternalName:    k8sSvc.Spec.ExternalName,
	}

	if k8sSvc.Spec.InternalTrafficPolicy != nil {
		spec.InternalTrafficPolicy = string(*k8sSvc.Spec.InternalTrafficPolicy)
	}

	// IPs
	spec.ClusterIPs = k8sSvc.Spec.ClusterIPs
	spec.ExternalIPs = k8sSvc.Spec.ExternalIPs

	return spec
}

// convertServiceNetwork 转换 Service Network 信息
func convertServiceNetwork(k8sSvc *corev1.Service) cluster.ServiceNetwork {
	network := cluster.ServiceNetwork{
		ClusterIPs:  k8sSvc.Spec.ClusterIPs,
		ExternalIPs: k8sSvc.Spec.ExternalIPs,
	}

	// LoadBalancer Ingress
	for _, ing := range k8sSvc.Status.LoadBalancer.Ingress {
		if ing.IP != "" {
			network.LoadBalancerIngress = append(network.LoadBalancerIngress, ing.IP)
		} else if ing.Hostname != "" {
			network.LoadBalancerIngress = append(network.LoadBalancerIngress, ing.Hostname)
		}
	}

	return network
}
