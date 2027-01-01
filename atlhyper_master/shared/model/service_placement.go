package model

// ServiceK8sRef 服务对到的 K8s 对象：在哪个 K8s 命名空间、哪个工作负载，按哪一步认出
type ServiceK8sRef struct {
	Namespace string `json:"namespace"`
	// Kind Deployment / StatefulSet / DaemonSet；Workload 是它在 K8s 里的名字。Pod 不全属于同一个工作负载时两者为空串
	Kind     string `json:"kind"`
	Workload string `json:"workload"`
	// Basis pod（数据带的 Pod 按所有者认）/ workload（数据带的工作负载名）/ name（同名 K8s Service 或工作负载）
	Basis string `json:"basis"`
}
