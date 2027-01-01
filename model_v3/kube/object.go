// Package kube 各领域共用的 K8s 名字：对象的名字与命名空间、指向一个对象、CPU 与内存的读法
package kube

import "time"

// ============================================================
// 公共元数据（K8s 资源通用）
// ============================================================

// CommonMeta 资源公共元数据
type CommonMeta struct {
	UID       string            `json:"uid"`
	Name      string            `json:"name"`
	Namespace string            `json:"namespace,omitempty"`
	Kind      string            `json:"kind"`
	NodeName  string            `json:"nodeName,omitempty"`
	OwnerKind string            `json:"ownerKind,omitempty"`
	OwnerName string            `json:"ownerName,omitempty"`
	Labels    map[string]string `json:"labels,omitempty"`
	CreatedAt time.Time         `json:"createdAt"`
}

// ============================================================
// 资源引用
// ============================================================

// ResourceRef 资源引用（如 Event 关联对象）
type ResourceRef struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
	UID       string `json:"uid,omitempty"`
	// APIVersion 对象的 API 组与版本（如 apps/v1）；旧版 Agent 不报，为空
	APIVersion string `json:"apiVersion,omitempty"`
}

// K8sRef K8s 对象引用
type K8sRef struct {
	Kind      string `json:"kind,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name,omitempty"`
	UID       string `json:"uid,omitempty"`
}

// ============================================================
// 通用枚举
// ============================================================

// HealthStatus 健康状态（跨域通用）
type HealthStatus string

const (
	HealthStatusHealthy  HealthStatus = "healthy"
	HealthStatusWarning  HealthStatus = "warning"
	HealthStatusCritical HealthStatus = "critical"
	HealthStatusUnknown  HealthStatus = "unknown"
)

// IsSidecarContainer 判断是否为服务网格 sidecar 容器
func IsSidecarContainer(name string) bool {
	switch name {
	case "linkerd-proxy", "linkerd-init":
		return true
	}
	return false
}
