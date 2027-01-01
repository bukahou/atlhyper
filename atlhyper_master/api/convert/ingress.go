// atlhyper_master_v2/model/convert/ingress.go
// cluster.Ingress → model.IngressItem / model.IngressDetail 转换函数
// IngressItems 做行展开：1 个 Ingress 含 N 个 host×path → N 行 IngressItem
package convert

import (
	"fmt"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// IngressItems 展开多个 Ingress 为行列表（1 Ingress → N 行）；services 用来判每行指向的 Service 在不在、有没有就绪的 Pod
func IngressItems(src []cluster.Ingress, services []cluster.Service) []model.IngressItem {
	if src == nil {
		return []model.IngressItem{}
	}
	byKey := make(map[string]*cluster.Service, len(services))
	for i := range services {
		byKey[services[i].Summary.Namespace+"/"+services[i].Summary.Name] = &services[i]
	}
	var rows []model.IngressItem
	for i := range src {
		for _, row := range expandIngress(&src[i]) {
			row.Status = ingressBackendStatus(byKey[row.Namespace+"/"+row.ServiceName], row.ServiceName)
			rows = append(rows, row)
		}
	}
	if rows == nil {
		return []model.IngressItem{}
	}
	return rows
}

// expandIngress 将单个 Ingress 展开为多行
func expandIngress(src *cluster.Ingress) []model.IngressItem {
	createdAt := src.Summary.CreatedAt.Format("2006-01-02T15:04:05Z07:00")

	// 检查每个 host 是否有 TLS
	tlsHosts := make(map[string]bool)
	for _, t := range src.Spec.TLS {
		for _, h := range t.Hosts {
			tlsHosts[h] = true
		}
	}

	var rows []model.IngressItem
	for _, rule := range src.Spec.Rules {
		host := rule.Host
		if host == "" {
			host = "*"
		}
		hasTLS := tlsHosts[rule.Host]

		for _, p := range rule.Paths {
			svcName, svcPort := extractBackend(p.Backend)
			rows = append(rows, model.IngressItem{
				Name:        src.Summary.Name,
				Namespace:   src.Summary.Namespace,
				Host:        host,
				Path:        p.Path,
				ServiceName: svcName,
				ServicePort: svcPort,
				TLS:         hasTLS,
				CreatedAt:   createdAt,
			})
		}

		// 无 paths 的 rule 也要展示
		if len(rule.Paths) == 0 {
			rows = append(rows, model.IngressItem{
				Name:      src.Summary.Name,
				Namespace: src.Summary.Namespace,
				Host:      host,
				Path:      "/",
				TLS:       hasTLS,
				CreatedAt: createdAt,
			})
		}
	}

	// 无 rules 时，用 defaultBackend
	if len(src.Spec.Rules) == 0 {
		svcName, svcPort := extractBackend(src.Spec.DefaultBackend)
		rows = append(rows, model.IngressItem{
			Name:        src.Summary.Name,
			Namespace:   src.Summary.Namespace,
			Host:        "*",
			Path:        "/",
			ServiceName: svcName,
			ServicePort: svcPort,
			TLS:         src.Summary.TLSEnabled,
			CreatedAt:   createdAt,
		})
	}

	return rows
}

// extractBackend 从 IngressBackend 提取 service name 和 port
func extractBackend(b *cluster.IngressBackend) (string, string) {
	if b == nil || b.Service == nil {
		return "", ""
	}
	port := b.Service.PortName
	if port == "" && b.Service.PortNumber > 0 {
		port = fmt.Sprintf("%d", b.Service.PortNumber)
	}
	return b.Service.Name, port
}
