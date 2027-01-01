// converter_ingress.go Ingress → cluster.Ingress。

package k8s

import (
	"time"

	"AtlHyper/model/cluster"

	networkingv1 "k8s.io/api/networking/v1"
)

// =============================================================================
// Ingress 转换
// =============================================================================

// ConvertIngress 转换 K8s Ingress 到 model/cluster（嵌套结构）
func ConvertIngress(k8sIng *networkingv1.Ingress) cluster.Ingress {
	now := time.Now()
	createdAt := k8sIng.CreationTimestamp.Time
	age := formatDuration(now.Sub(createdAt))

	// 收集 hosts 和统计 paths
	var hosts []string
	pathsCount := 0
	for _, rule := range k8sIng.Spec.Rules {
		if rule.Host != "" {
			hosts = append(hosts, rule.Host)
		}
		if rule.HTTP != nil {
			pathsCount += len(rule.HTTP.Paths)
		}
	}

	// 获取 IngressClass（优先 spec.ingressClassName，其次 annotation）
	ingressClass := ""
	if k8sIng.Spec.IngressClassName != nil {
		ingressClass = *k8sIng.Spec.IngressClassName
	} else if v, ok := k8sIng.Annotations["kubernetes.io/ingress.class"]; ok {
		ingressClass = v
	}

	// 构建 Ingress
	ing := cluster.Ingress{
		Summary: cluster.IngressSummary{
			Name:         k8sIng.Name,
			Namespace:    k8sIng.Namespace,
			CreatedAt:    createdAt,
			Age:          age,
			IngressClass: ingressClass,
			HostsCount:   len(hosts),
			PathsCount:   pathsCount,
			TLSEnabled:   len(k8sIng.Spec.TLS) > 0,
			Hosts:        hosts,
		},
		Spec: cluster.IngressSpec{
			IngressClassName: ingressClass,
		},
		Labels:      k8sIng.Labels,
		Annotations: cluster.ReportableAnnotations(k8sIng.Annotations),
	}

	// 默认后端
	if k8sIng.Spec.DefaultBackend != nil {
		ing.Spec.DefaultBackend = convertIngressBackend(k8sIng.Spec.DefaultBackend)
	}

	// 规则
	for _, rule := range k8sIng.Spec.Rules {
		r := cluster.IngressRule{
			Host: rule.Host,
		}
		if rule.HTTP != nil {
			for _, path := range rule.HTTP.Paths {
				p := cluster.IngressPath{
					Path:     path.Path,
					PathType: string(*path.PathType),
					Backend:  convertIngressBackend(&path.Backend),
				}
				r.Paths = append(r.Paths, p)
			}
		}
		ing.Spec.Rules = append(ing.Spec.Rules, r)
	}

	// TLS
	for _, tls := range k8sIng.Spec.TLS {
		ing.Spec.TLS = append(ing.Spec.TLS, cluster.IngressTLS{
			Hosts:      tls.Hosts,
			SecretName: tls.SecretName,
		})
	}

	// Status - LoadBalancer IPs
	for _, ingress := range k8sIng.Status.LoadBalancer.Ingress {
		if ingress.IP != "" {
			ing.Status.LoadBalancer = append(ing.Status.LoadBalancer, ingress.IP)
		} else if ingress.Hostname != "" {
			ing.Status.LoadBalancer = append(ing.Status.LoadBalancer, ingress.Hostname)
		}
	}

	return ing
}

// convertIngressBackend 转换 Ingress Backend
func convertIngressBackend(backend *networkingv1.IngressBackend) *cluster.IngressBackend {
	if backend == nil {
		return nil
	}

	b := &cluster.IngressBackend{}

	if backend.Service != nil {
		b.Type = "Service"
		b.Service = &cluster.IngressServiceBackend{
			Name: backend.Service.Name,
		}
		if backend.Service.Port.Name != "" {
			b.Service.PortName = backend.Service.Port.Name
		}
		if backend.Service.Port.Number != 0 {
			b.Service.PortNumber = backend.Service.Port.Number
		}
	}

	if backend.Resource != nil {
		b.Type = "Resource"
		b.Resource = &cluster.IngressResourceRef{
			Kind: backend.Resource.Kind,
			Name: backend.Resource.Name,
		}
		if backend.Resource.APIGroup != nil {
			b.Resource.APIGroup = *backend.Resource.APIGroup
		}
	}

	return b
}
