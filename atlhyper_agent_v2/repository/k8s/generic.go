package k8s

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// genericRepository 通用操作仓库实现
type genericRepository struct {
	client sdk.K8sClient
}

// NewGenericRepository 创建通用操作仓库
func NewGenericRepository(client sdk.K8sClient) repository.GenericRepository {
	return &genericRepository{client: client}
}

// =============================================================================
// 删除操作
// =============================================================================

// DeletePod 删除 Pod
func (r *genericRepository) DeletePod(ctx context.Context, namespace, name string, opts model.DeleteOptions, guard command.WriteGuard) error {
	return r.client.DeletePod(ctx, namespace, name, sdk.DeleteOptions{
		GracePeriodSeconds: opts.GracePeriodSeconds,
		Force:              opts.Force,
	}, guard)
}

// =============================================================================
// 工作负载（Deployment / StatefulSet / DaemonSet）的写操作
// =============================================================================

// ScaleWorkload 改副本数（Deployment / StatefulSet）
func (r *genericRepository) ScaleWorkload(ctx context.Context, kind, namespace, name string, replicas int32, guard command.WriteGuard) error {
	return r.client.ScaleWorkload(ctx, kind, namespace, name, replicas, guard)
}

// RestartWorkload 滚动重启
func (r *genericRepository) RestartWorkload(ctx context.Context, kind, namespace, name string, guard command.WriteGuard) error {
	return r.client.RestartWorkload(ctx, kind, namespace, name, guard)
}

// UpdateWorkloadImage 更新容器镜像
func (r *genericRepository) UpdateWorkloadImage(ctx context.Context, kind, namespace, name, container, image string, guard command.WriteGuard) error {
	return r.client.UpdateWorkloadImage(ctx, kind, namespace, name, container, image, guard)
}

// SetWorkloadResources 改容器的 requests / limits
func (r *genericRepository) SetWorkloadResources(ctx context.Context, kind, namespace, name, container string, requests, limits map[string]string, guard command.WriteGuard) error {
	return r.client.SetWorkloadResources(ctx, kind, namespace, name, container, requests, limits, guard)
}

// =============================================================================
// Node 操作
// =============================================================================

// CordonNode 封锁节点
func (r *genericRepository) CordonNode(ctx context.Context, name string, guard command.WriteGuard) error {
	return r.client.CordonNode(ctx, name, guard)
}

// UncordonNode 解封节点
func (r *genericRepository) UncordonNode(ctx context.Context, name string, guard command.WriteGuard) error {
	return r.client.UncordonNode(ctx, name, guard)
}

// =============================================================================
// 配置数据获取
// =============================================================================

// GetConfigMapData 获取 ConfigMap 数据内容
func (r *genericRepository) GetConfigMapData(ctx context.Context, namespace, name string) (map[string]string, error) {
	cm, err := r.client.GetConfigMap(ctx, namespace, name)
	if err != nil {
		return nil, err
	}
	return cm.Data, nil
}

// GetSecretContent 见 repository.SecretContentRepository
func (r *genericRepository) GetSecretContent(ctx context.Context, namespace, name string) (*cluster.Secret, map[string]string, error) {
	secret, err := r.client.GetSecret(ctx, namespace, name)
	if err != nil {
		return nil, nil, err
	}
	values := make(map[string]string, len(secret.Data))
	for k, v := range secret.Data {
		values[k] = string(v)
	}
	meta := ConvertSecret(secret)
	return &meta, values, nil
}

// ListPodSpecs 见 repository.SecretContentRepository
func (r *genericRepository) ListPodSpecs(ctx context.Context, namespace string) ([]cluster.Pod, error) {
	k8sPods, err := r.client.ListPods(ctx, namespace, sdk.ListOptions{})
	if err != nil {
		return nil, err
	}
	pods := make([]cluster.Pod, len(k8sPods))
	for i := range k8sPods {
		pods[i] = ConvertPod(&k8sPods[i])
	}
	return pods, nil
}

// GetWorkloadPod 见 repository.SecretContentRepository
func (r *genericRepository) GetWorkloadPod(ctx context.Context, kind, namespace, name string) (*cluster.Pod, error) {
	var template *corev1.PodTemplateSpec
	switch kind {
	case "Deployment":
		d, err := r.client.GetDeployment(ctx, namespace, name)
		if err != nil {
			return nil, err
		}
		template = &d.Spec.Template
	case "StatefulSet":
		s, err := r.client.GetStatefulSet(ctx, namespace, name)
		if err != nil {
			return nil, err
		}
		template = &s.Spec.Template
	case "DaemonSet":
		d, err := r.client.GetDaemonSet(ctx, namespace, name)
		if err != nil {
			return nil, err
		}
		template = &d.Spec.Template
	default:
		return nil, fmt.Errorf("不支持的对象类型 %q", kind)
	}
	pod := ConvertPod(&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name}, Spec: template.Spec})
	return &pod, nil
}

// =============================================================================
// 动态查询
// =============================================================================

// Execute 执行动态查询 (仅 GET)
func (r *genericRepository) Execute(ctx context.Context, req *model.DynamicRequest) (*model.DynamicResponse, error) {
	sdkReq := sdk.DynamicRequest{
		Path:  req.Path,
		Query: req.Query,
	}

	sdkResp, err := r.client.Dynamic(ctx, sdkReq)
	if err != nil {
		return nil, err
	}

	return &model.DynamicResponse{
		StatusCode: sdkResp.StatusCode,
		Body:       sdkResp.Body,
	}, nil
}
