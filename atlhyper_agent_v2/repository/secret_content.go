package repository

import (
	"context"

	"AtlHyper/model_v3/cluster"
)

// SecretContentRepository 现场读 Secret 的内容，与判断它是谁在用要的 Pod
type SecretContentRepository interface {
	// GetSecretContent 一个 Secret 的元数据（类型、有哪些键）与内容（解码后）
	GetSecretContent(ctx context.Context, namespace, name string) (*cluster.Secret, map[string]string, error)
	// ListPodSpecs 一个命名空间里现在的 Pod（不带用量）
	ListPodSpecs(ctx context.Context, namespace string) ([]cluster.Pod, error)
}
