package cluster

// GatewayNameLabel Gateway API 约定实现给它为一个 Gateway 建的资源（Service、Deployment 等）打的标签，值 = Gateway 的名字
const GatewayNameLabel = "gateway.networking.k8s.io/gateway-name"

// 认不出网关背后工作负载的原因（GatewayWorkload 的 why）
const (
	GatewayWorkloadNoService  = "no_service"  // 同命名空间里没有带 GatewayNameLabel = 这个网关的 Service
	GatewayWorkloadNoSelector = "no_selector" // 有这样的 Service，但没有选择器（端点由网关实现自己管）
	GatewayWorkloadNoPods     = "no_pods"     // 选择器选不中 Pod，或选中的 Pod 不同属一个工作负载
)

// GatewayWorkload 一个 Gateway 背后的工作负载：同命名空间里带 GatewayNameLabel = 它的名字、有选择器的 Service，
// 按选择器选中的 Pod 同属的 Deployment / StatefulSet / DaemonSet。只按标签与选择器认，⛔ 不按名字猜；
// 认不出时 name 为空，why 为原因（GatewayWorkload*）
func (s *ClusterSnapshot) GatewayWorkload(namespace, name string) (kind, workload, why string) {
	why = GatewayWorkloadNoService
	for i := range s.Services {
		svc := &s.Services[i]
		if svc.Summary.Namespace != namespace || svc.Labels[GatewayNameLabel] != name {
			continue
		}
		if len(svc.Selector) == 0 {
			if why == GatewayWorkloadNoService {
				why = GatewayWorkloadNoSelector
			}
			continue
		}
		if k, w := s.commonOwner(s.PodsSelectedBy(namespace, svc.Selector)); w != "" {
			return k, w, ""
		}
		why = GatewayWorkloadNoPods
	}
	return "", "", why
}
