// atlhyper_master_v2/model/daemonset.go
// DaemonSet Web API 响应类型（camelCase JSON tag，扁平结构）
package model

// DaemonSetItem DaemonSet 列表项（扁平）
type DaemonSetItem struct {
	Name         string `json:"name"`
	Namespace    string `json:"namespace"`
	Desired      int32  `json:"desired"`
	Current      int32  `json:"current"`
	Ready        int32  `json:"ready"`
	Available    int32  `json:"available"`
	Misscheduled int32  `json:"misscheduled"`
	CreatedAt    string `json:"createdAt"`
	Age          string `json:"age"`
	// 以下是新界面资源清单要的：就绪「3 / 3」、上次更新（最近一次发布，RFC 3339）、状态标签
	ReadyText string     `json:"readyText"`
	UpdatedAt string     `json:"updatedAt"`
	Status    ViewStatus `json:"status"`    // code：ready / updating / degraded / down / stopped
	Image     string     `json:"image"`     // 第一个容器的镜像
	ImageText string     `json:"imageText"` // 镜像的最后一段（不带仓库与目录）
}
