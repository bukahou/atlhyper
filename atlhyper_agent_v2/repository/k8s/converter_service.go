// converter_service.go Service → cluster.Service。

package k8s

import (
	"time"

	"AtlHyper/model_v3/cluster"

	corev1 "k8s.io/api/core/v1"
)

// =============================================================================
// Service 转换
// =============================================================================

// ConvertService 转换 K8s Service 到 model_v3（嵌套结构）
func ConvertService(k8sSvc *corev1.Service) cluster.Service {
	now := time.Now()
	createdAt := k8sSvc.CreationTimestamp.Time
	age := formatDuration(now.Sub(createdAt))

	svcType := string(k8sSvc.Spec.Type)
	if svcType == "" {
		svcType = "ClusterIP"
	}

	// 构建 badges
	badges := make([]string, 0)
	if svcType == "LoadBalancer" {
		badges = append(badges, "LB")
	} else if svcType == "NodePort" {
		badges = append(badges, "NodePort")
	} else if k8sSvc.Spec.ClusterIP == "None" {
		badges = append(badges, "Headless")
	}
	if k8sSvc.Spec.ExternalName != "" {
		badges = append(badges, "ExternalName")
	}

	svc := cluster.Service{
		// Summary
		Summary: cluster.ServiceSummary{
			Name:         k8sSvc.Name,
			Namespace:    k8sSvc.Namespace,
			Type:         svcType,
			CreatedAt:    createdAt,
			Age:          age,
			PortsCount:   len(k8sSvc.Spec.Ports),
			HasSelector:  len(k8sSvc.Spec.Selector) > 0,
			Badges:       badges,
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
		appProtocol := ""
		if p.AppProtocol != nil {
			appProtocol = *p.AppProtocol
		}
		svc.Ports = append(svc.Ports, cluster.ServicePort{
			Name:        p.Name,
			Protocol:    string(p.Protocol),
			Port:        p.Port,
			TargetPort:  p.TargetPort.String(),
			NodePort:    p.NodePort,
			AppProtocol: appProtocol,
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

	// Session Affinity Timeout
	if k8sSvc.Spec.SessionAffinityConfig != nil &&
		k8sSvc.Spec.SessionAffinityConfig.ClientIP != nil &&
		k8sSvc.Spec.SessionAffinityConfig.ClientIP.TimeoutSeconds != nil {
		timeout := *k8sSvc.Spec.SessionAffinityConfig.ClientIP.TimeoutSeconds
		spec.SessionAffinityTimeoutSeconds = &timeout
	}

	// Traffic Policies
	if k8sSvc.Spec.ExternalTrafficPolicy != "" {
		spec.ExternalTrafficPolicy = string(k8sSvc.Spec.ExternalTrafficPolicy)
	}
	if k8sSvc.Spec.InternalTrafficPolicy != nil {
		spec.InternalTrafficPolicy = string(*k8sSvc.Spec.InternalTrafficPolicy)
	}

	// IP Families
	for _, f := range k8sSvc.Spec.IPFamilies {
		spec.IPFamilies = append(spec.IPFamilies, string(f))
	}
	if k8sSvc.Spec.IPFamilyPolicy != nil {
		spec.IPFamilyPolicy = string(*k8sSvc.Spec.IPFamilyPolicy)
	}

	// IPs
	spec.ClusterIPs = k8sSvc.Spec.ClusterIPs
	spec.ExternalIPs = k8sSvc.Spec.ExternalIPs

	// LoadBalancer 相关
	if k8sSvc.Spec.LoadBalancerClass != nil {
		spec.LoadBalancerClass = *k8sSvc.Spec.LoadBalancerClass
	}
	spec.LoadBalancerSourceRanges = k8sSvc.Spec.LoadBalancerSourceRanges
	spec.PublishNotReadyAddresses = k8sSvc.Spec.PublishNotReadyAddresses
	if k8sSvc.Spec.AllocateLoadBalancerNodePorts != nil {
		spec.AllocateLoadBalancerNodePorts = k8sSvc.Spec.AllocateLoadBalancerNodePorts
	}
	spec.HealthCheckNodePort = k8sSvc.Spec.HealthCheckNodePort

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

	// IP Families
	for _, f := range k8sSvc.Spec.IPFamilies {
		network.IPFamilies = append(network.IPFamilies, string(f))
	}
	if k8sSvc.Spec.IPFamilyPolicy != nil {
		network.IPFamilyPolicy = string(*k8sSvc.Spec.IPFamilyPolicy)
	}

	// Traffic Policies
	if k8sSvc.Spec.ExternalTrafficPolicy != "" {
		network.ExternalTrafficPolicy = string(k8sSvc.Spec.ExternalTrafficPolicy)
	}
	if k8sSvc.Spec.InternalTrafficPolicy != nil {
		network.InternalTrafficPolicy = string(*k8sSvc.Spec.InternalTrafficPolicy)
	}

	return network
}
