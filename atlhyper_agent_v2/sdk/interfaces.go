// Package sdk 封装外部客户端
//
// interfaces.go - 统一接口定义
//
// SDK 层是 Agent 与外部系统交互的唯一入口。
// 上层代码只依赖本包接口，完全隔离底层实现细节。
//
// 客户端:
//   - K8sClient:        封装 client-go，主动拉取 K8s API Server
//   - ClickHouseClient: 封装 clickhouse-go，查询 ClickHouse 时序数据
//
// 架构位置:
//
//	Repository
//	    ↓ 调用
//	SDK (本包) ← 外部客户端封装
//	    ↓ 使用
//	client-go / clickhouse-go
//	    ↓
//	K8s API Server / ClickHouse
package sdk

import (
	"AtlHyper/model_v3/command"
	"context"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/client-go/rest"
)

// K8sClient K8s 客户端接口
//
// 封装所有 K8s API 操作。上层只依赖此接口，不直接使用 client-go。
// 接口按资源类型分组，每组包含 List/Get 等操作。
type K8sClient interface {
	// =========================================================================
	// Pod 操作
	// =========================================================================

	ListPods(ctx context.Context, namespace string, opts ListOptions) ([]corev1.Pod, error)
	GetPod(ctx context.Context, namespace, name string) (*corev1.Pod, error)
	DeletePod(ctx context.Context, namespace, name string, opts DeleteOptions, guard command.WriteGuard) error
	GetPodLogs(ctx context.Context, namespace, name string, opts LogOptions) (string, error)

	// =========================================================================
	// Node 操作
	// =========================================================================

	ListNodes(ctx context.Context, opts ListOptions) ([]corev1.Node, error)
	GetNode(ctx context.Context, name string) (*corev1.Node, error)
	ListNodeMetrics(ctx context.Context) (map[string]NodeMetrics, error)
	ListPodMetrics(ctx context.Context) (map[string]PodMetrics, error)
	CordonNode(ctx context.Context, name string, guard command.WriteGuard) error
	UncordonNode(ctx context.Context, name string, guard command.WriteGuard) error

	// =========================================================================
	// Deployment 操作
	// =========================================================================

	ListDeployments(ctx context.Context, namespace string, opts ListOptions) ([]appsv1.Deployment, error)
	GetDeployment(ctx context.Context, namespace, name string) (*appsv1.Deployment, error)

	// 写操作都带护栏（guard）：真正写的那一步自己核对，同一条指令不写第二次；写没写上分不清时返回 ErrWriteUnverified。
	// 以下四项对三种工作负载（kind 为 Deployment / StatefulSet / DaemonSet）；DaemonSet 没有副本数，不能扩缩
	ScaleWorkload(ctx context.Context, kind, namespace, name string, replicas int32, guard command.WriteGuard) error
	RestartWorkload(ctx context.Context, kind, namespace, name string, guard command.WriteGuard) error
	UpdateWorkloadImage(ctx context.Context, kind, namespace, name, container, image string, guard command.WriteGuard) error
	// SetWorkloadResources 改一个容器的 requests / limits（只改给出的项）
	SetWorkloadResources(ctx context.Context, kind, namespace, name, container string, requests, limits map[string]string, guard command.WriteGuard) error

	// =========================================================================
	// StatefulSet 操作
	// =========================================================================

	ListStatefulSets(ctx context.Context, namespace string, opts ListOptions) ([]appsv1.StatefulSet, error)
	GetStatefulSet(ctx context.Context, namespace, name string) (*appsv1.StatefulSet, error)

	// =========================================================================
	// DaemonSet 操作
	// =========================================================================

	ListDaemonSets(ctx context.Context, namespace string, opts ListOptions) ([]appsv1.DaemonSet, error)
	GetDaemonSet(ctx context.Context, namespace, name string) (*appsv1.DaemonSet, error)

	// =========================================================================
	// ReplicaSet 操作
	// =========================================================================

	ListReplicaSets(ctx context.Context, namespace string, opts ListOptions) ([]appsv1.ReplicaSet, error)

	// =========================================================================
	// Service 操作
	// =========================================================================

	ListServices(ctx context.Context, namespace string, opts ListOptions) ([]corev1.Service, error)
	GetService(ctx context.Context, namespace, name string) (*corev1.Service, error)
	// ListEndpointSlices Service 的后端分片（discovery.k8s.io/v1；要 endpointslices 的 list 权限）
	ListEndpointSlices(ctx context.Context, namespace string) ([]discoveryv1.EndpointSlice, error)

	// =========================================================================
	// Ingress 操作
	// =========================================================================

	ListIngresses(ctx context.Context, namespace string, opts ListOptions) ([]networkingv1.Ingress, error)
	GetIngress(ctx context.Context, namespace, name string) (*networkingv1.Ingress, error)

	// =========================================================================
	// ConfigMap 操作
	// =========================================================================

	ListConfigMaps(ctx context.Context, namespace string, opts ListOptions) ([]corev1.ConfigMap, error)
	GetConfigMap(ctx context.Context, namespace, name string) (*corev1.ConfigMap, error)

	// =========================================================================
	// Secret 操作
	// =========================================================================

	ListSecrets(ctx context.Context, namespace string, opts ListOptions) ([]corev1.Secret, error)
	GetSecret(ctx context.Context, namespace, name string) (*corev1.Secret, error)

	// =========================================================================
	// Namespace 操作
	// =========================================================================

	ListNamespaces(ctx context.Context, opts ListOptions) ([]corev1.Namespace, error)
	GetNamespace(ctx context.Context, name string) (*corev1.Namespace, error)

	// =========================================================================
	// Event 操作
	// =========================================================================

	ListEvents(ctx context.Context, namespace string, opts ListOptions) ([]corev1.Event, error)

	// =========================================================================
	// Job 操作
	// =========================================================================

	ListJobs(ctx context.Context, namespace string, opts ListOptions) ([]batchv1.Job, error)
	GetJob(ctx context.Context, namespace, name string) (*batchv1.Job, error)

	// =========================================================================
	// CronJob 操作
	// =========================================================================

	ListCronJobs(ctx context.Context, namespace string, opts ListOptions) ([]batchv1.CronJob, error)
	GetCronJob(ctx context.Context, namespace, name string) (*batchv1.CronJob, error)

	// =========================================================================
	// PV/PVC 操作
	// =========================================================================

	ListPersistentVolumes(ctx context.Context, opts ListOptions) ([]corev1.PersistentVolume, error)
	ListPersistentVolumeClaims(ctx context.Context, namespace string, opts ListOptions) ([]corev1.PersistentVolumeClaim, error)

	// =========================================================================
	// ResourceQuota 操作
	// =========================================================================

	ListResourceQuotas(ctx context.Context, namespace string, opts ListOptions) ([]corev1.ResourceQuota, error)

	// =========================================================================
	// LimitRange 操作
	// =========================================================================

	ListLimitRanges(ctx context.Context, namespace string, opts ListOptions) ([]corev1.LimitRange, error)

	// =========================================================================
	// NetworkPolicy 操作
	// =========================================================================

	ListNetworkPolicies(ctx context.Context, namespace string, opts ListOptions) ([]networkingv1.NetworkPolicy, error)

	// =========================================================================
	// ServiceAccount 操作
	// =========================================================================

	ListServiceAccounts(ctx context.Context, namespace string, opts ListOptions) ([]corev1.ServiceAccount, error)

	// =========================================================================
	// HPA 操作
	// =========================================================================

	// ListHorizontalPodAutoscalers 所有命名空间的 HPA（autoscaling/v2；要 horizontalpodautoscalers 的 list 权限）
	ListHorizontalPodAutoscalers(ctx context.Context) ([]autoscalingv2.HorizontalPodAutoscaler, error)

	// =========================================================================
	// 通用操作
	// =========================================================================

	Dynamic(ctx context.Context, req DynamicRequest) (*DynamicResponse, error)

	// RestConfig 返回 REST 配置（用于构建 dynamic/discovery 客户端）
	RestConfig() *rest.Config
}

// =============================================================================
// ClickHouse 客户端
// =============================================================================

// Rows 多行结果（*sql.Rows 满足）
type Rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close() error
}

// Row 单行结果（*sql.Row 满足）
type Row interface {
	Scan(dest ...any) error
}

// ClickHouseClient ClickHouse 查询客户端接口
//
// 封装 ClickHouse 数据库操作。用于查询 OTel 指标、日志、追踪等时序数据。
//
// 架构位置:
//
//	CH Repository
//	    ↓ 调用
//	SDK (ClickHouseClient)
//	    ↓ 使用
//	clickhouse-go
//	    ↓
//	ClickHouse Server
type ClickHouseClient interface {
	// Query 执行查询，返回多行结果；读完或不再读时要 Close。同时跑几条有上限，满了在这里等（到 ctx 结束为止）
	Query(ctx context.Context, query string, args ...any) (Rows, error)

	// QueryRow 执行查询，返回单行结果；一定要 Scan
	QueryRow(ctx context.Context, query string, args ...any) Row

	// Close 关闭连接
	Close() error
}

// ClickHouseStore 除了查，还能改库里的表。只给管表的那一处用（repository/ch/memorytables），⛔ 别处拿 ClickHouseClient
type ClickHouseStore interface {
	ClickHouseClient

	// Exec 执行一条不返回数据的语句。不占查询的名额，可以在 Alone 里用
	Exec(ctx context.Context, statement string) error

	// Alone 经这个客户端的查询都不在跑时做 do，做完之前新来的查询等着；最多等 wait，等不到就不做、返回错误。
	// ⛔ do 里不能查（会一直等自己），也不能做久的事
	Alone(ctx context.Context, wait time.Duration, do func() error) error
}
