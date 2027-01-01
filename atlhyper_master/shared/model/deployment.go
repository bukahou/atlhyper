// atlhyper_master_v2/model/deployment.go
// Deployment Web API 响应类型（camelCase JSON tag，扁平结构）
package model

// DeploymentItem Deployment 列表项（扁平）
type DeploymentItem struct {
	Name       string `json:"name"`
	Namespace  string `json:"namespace"`
	Image      string `json:"image"`
	ImageText  string `json:"imageText"` // 镜像的最后一段（不带仓库与目录）：checkout:3.5.7
	Replicas   string `json:"replicas"`
	LabelCount int    `json:"labelCount"`
	AnnoCount  int    `json:"annoCount"`
	CreatedAt  string `json:"createdAt"`
	// 以下是新界面资源清单要的：就绪「3 / 3」、上次更新（最近一次发布，RFC 3339）、状态标签
	ReadyText string     `json:"readyText"`
	UpdatedAt string     `json:"updatedAt"`
	Status    ViewStatus `json:"status"` // code：ready / updating / degraded / down / stopped
}
