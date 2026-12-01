// atlhyper_master_v2/model/statefulset.go
// StatefulSet Web API 响应类型（camelCase JSON tag，扁平结构）
package model

// StatefulSetItem StatefulSet 列表项（扁平）
type StatefulSetItem struct {
	Name        string `json:"name"`
	Namespace   string `json:"namespace"`
	Replicas    int32  `json:"replicas"`
	Ready       int32  `json:"ready"`
	Current     int32  `json:"current"`
	Updated     int32  `json:"updated"`
	Available   int32  `json:"available"`
	CreatedAt   string `json:"createdAt"`
	Age         string `json:"age"`
	ServiceName string `json:"serviceName"`
	// 以下是新界面资源清单要的：就绪「3 / 3」、上次更新（最近一次发布，RFC 3339）、状态标签
	ReadyText string     `json:"readyText"`
	UpdatedAt string     `json:"updatedAt"`
	Status    ViewStatus `json:"status"`  // code：ready / updating / degraded / down / stopped
	Image     string     `json:"image"`   // 第一个容器的镜像
	Storage   string     `json:"storage"` // 每个实例申请的存储，如「data 20Gi」；没有时为空串
}

// StatefulSetDetail StatefulSet 详情（扁平顶层 + 嵌套子结构）
type StatefulSetDetail struct {
	// 基本信息（扁平）
	Name        string `json:"name"`
	Namespace   string `json:"namespace"`
	Replicas    int32  `json:"replicas"`
	Ready       int32  `json:"ready"`
	Current     int32  `json:"current"`
	Updated     int32  `json:"updated"`
	Available   int32  `json:"available"`
	CreatedAt   string `json:"createdAt"`
	Age         string `json:"age,omitempty"`
	ServiceName string `json:"serviceName,omitempty"`
	Selector    string `json:"selector,omitempty"`

	// 嵌套结构（使用 interface{} 保持前端灵活性）
	Spec       interface{} `json:"spec,omitempty"`
	Template   interface{} `json:"template,omitempty"`
	Status     interface{} `json:"status,omitempty"`
	Conditions interface{} `json:"conditions,omitempty"`
	Rollout    interface{} `json:"rollout,omitempty"`

	// 元数据
	Labels      map[string]string `json:"labels,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
}
