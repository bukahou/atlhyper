// atlhyper_master_v2/model/ingress.go
// Ingress Web API 响应类型（camelCase JSON tag，扁平结构）
package model

// IngressItem Ingress 列表项（扁平）
type IngressItem struct {
	Name        string `json:"name"`
	Namespace   string `json:"namespace"`
	Host        string `json:"host"`
	Path        string `json:"path"`
	ServiceName string `json:"serviceName"`
	ServicePort string `json:"servicePort"`
	TLS         bool   `json:"tls"`
	// Status 这一行指向的 Service：ready / backend_partial / backend_down / backend_missing / unknown
	Status    ViewStatus `json:"status"`
	CreatedAt string     `json:"createdAt"`
}
