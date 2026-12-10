// atlhyper_master_v2/model/service.go
// Service Web API 响应类型（camelCase JSON tag，扁平结构）
package model

// ServiceItem Service 列表项（扁平）
type ServiceItem struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Type      string `json:"type"`
	ClusterIP string `json:"clusterIP"`
	Ports     string `json:"ports"` // 格式化字符串，如 "80:30080/TCP→8080"
	Protocol  string `json:"protocol"`
	Selector  string `json:"selector"` // 格式化字符串，如 "app=nginx,tier=frontend"
	CreatedAt string `json:"createdAt"`
	// Pods 后面的 Pod（取自 EndpointSlice 的就绪数 / 总数）；没有后端信息时为 null
	Pods *ServicePods `json:"pods"`
	// Status 后面的 Pod：ready / partial / no_ready / no_pods / no_selector / unknown
	Status ViewStatus `json:"status"`
}

// ServicePods Service 后面有几个 Pod、几个就绪
type ServicePods struct {
	Ready int `json:"ready"`
	Total int `json:"total"`
}
