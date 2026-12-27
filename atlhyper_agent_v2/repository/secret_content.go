package repository

import (
	"context"

	"AtlHyper/model_v3/cluster"
)

// SecretContentRepository 现场读 Secret 的内容，与判断一个 Secret、一个工作负载是不是 AtlHyper 自己的要的 Pod
type SecretContentRepository interface {
	// GetSecretContent 一个 Secret 的元数据（类型、有哪些键）与内容（解码后）
	GetSecretContent(ctx context.Context, namespace, name string) (*cluster.Secret, map[string]string, error)
	// ListPodSpecs 一个命名空间里现在的 Pod（不带用量）
	ListPodSpecs(ctx context.Context, namespace string) ([]cluster.Pod, error)
	// GetWorkloadPod 一个工作负载按 Pod 模板会跑成的 Pod（含初始化容器，没有状态）
	GetWorkloadPod(ctx context.Context, kind, namespace, name string) (*cluster.Pod, error)
}
