// atlhyper_master_v2/model/resource_detail.go
// 资源抽屉里单个对象的详情：各类共用的小结构
package model

// DetailRef 指向另一个对象（抽屉里可以点过去）；集群级对象 namespace 为空
type DetailRef struct {
	Kind      string `json:"kind"` // 小写的 K8s 类型，如 deployment、persistentvolumeclaim
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// DetailResources CPU 与内存；没写的为 null（⛔ 不当成 0）
type DetailResources struct {
	CPUCores    *float64 `json:"cpuCores"`
	MemoryBytes *int64   `json:"memoryBytes"`
}

// DetailProbe 健康检查：type 为 http / tcp / exec / grpc
type DetailProbe struct {
	Type             string `json:"type"`
	Path             string `json:"path"`
	Port             int32  `json:"port"`
	Command          string `json:"command"`
	PeriodSeconds    int32  `json:"periodSeconds"`
	FailureThreshold int32  `json:"failureThreshold"`
}

// DetailContainer 模板里的一个容器
type DetailContainer struct {
	Name  string `json:"name"`
	Image string `json:"image"`
	// Sidecar 写成初始化容器、一直跑到 Pod 结束的（排在主容器后面）
	Sidecar   bool            `json:"sidecar"`
	Requests  DetailResources `json:"requests"`
	Limits    DetailResources `json:"limits"`
	Ports     []DetailPort    `json:"ports"`
	Readiness *DetailProbe    `json:"readiness"`
	Liveness  *DetailProbe    `json:"liveness"`
}

// DetailPort 容器端口
type DetailPort struct {
	Name     string `json:"name"`
	Port     int32  `json:"port"`
	Protocol string `json:"protocol"`
}

// DetailPod 工作负载下面的一个 Pod
type DetailPod struct {
	Name         string      `json:"name"`
	Namespace    string      `json:"namespace"`
	Node         string      `json:"node"`
	StatusLevel  StatusLevel `json:"statusLevel"`
	StatusReason string      `json:"statusReason"`
	Ready        bool        `json:"ready"`
	Restarts     int32       `json:"restarts"`
	CreatedAt    string      `json:"createdAt"`
}

// DetailStrategy 更新方式：type 为 rolling_update / recreate / on_delete
type DetailStrategy struct {
	Type           string `json:"type"`
	MaxUnavailable string `json:"maxUnavailable"`
	MaxSurge       string `json:"maxSurge"`
	Partition      *int32 `json:"partition"`
}
