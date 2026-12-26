// Package k8s K8sClient 接口的具体实现
//
// apps.go - appsv1 资源操作
//
// 本文件实现 appsv1 API 组的资源操作：
//   - Deployment: List, Get, Scale, Restart, UpdateImage
//   - StatefulSet: List, Get
//   - DaemonSet: List, Get
//   - ReplicaSet: List
package k8s

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/command"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// =============================================================================
// Deployment 操作
// =============================================================================

func (c *Client) ListDeployments(ctx context.Context, namespace string, opts sdk.ListOptions) ([]appsv1.Deployment, error) {
	listOpts := metav1.ListOptions{
		LabelSelector: opts.LabelSelector,
		FieldSelector: opts.FieldSelector,
		Limit:         opts.Limit,
	}
	list, err := c.clientset.AppsV1().Deployments(namespace).List(ctx, listOpts)
	if err != nil {
		return nil, err
	}
	return list.Items, nil
}

func (c *Client) GetDeployment(ctx context.Context, namespace, name string) (*appsv1.Deployment, error) {
	return c.clientset.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
}

// unsupportedKind 写动作只对三种工作负载做
func unsupportedKind(kind string) error {
	return fmt.Errorf("不支持的对象类型 %q（只支持 Deployment / StatefulSet / DaemonSet）", kind)
}

// ScaleWorkload 改副本数（Deployment / StatefulSet；DaemonSet 没有副本数）。改对象的 spec.replicas 而不走 Scale 子资源：
// 「哪条指令写的」要与副本数记在同一次写入里，子资源带不了
func (c *Client) ScaleWorkload(ctx context.Context, kind, namespace, name string, replicas int32, guard command.WriteGuard) error {
	if kind == "DaemonSet" {
		return unsupportedKind(kind)
	}
	return c.writeWorkload(ctx, kind, namespace, name, guard, func(*corev1.PodSpec) (patchBody, error) {
		return patchBody{"spec": map[string]any{"replicas": replicas}}, nil
	})
}

// RestartWorkload 改 Pod 模板的 annotation 触发滚动更新
func (c *Client) RestartWorkload(ctx context.Context, kind, namespace, name string, guard command.WriteGuard) error {
	return c.writeWorkload(ctx, kind, namespace, name, guard, func(*corev1.PodSpec) (patchBody, error) {
		return restartPatch(time.Now()), nil
	})
}

// UpdateWorkloadImage 改一个容器的镜像，触发滚动更新
//
// container 必填：改哪个容器由调用方明确指定（参数在 command.UpdateImageParams 里校验）
func (c *Client) UpdateWorkloadImage(ctx context.Context, kind, namespace, name, container, image string, guard command.WriteGuard) error {
	return c.writeWorkload(ctx, kind, namespace, name, guard, func(pod *corev1.PodSpec) (patchBody, error) {
		if _, err := findContainer(pod, container); err != nil {
			return nil, err
		}
		return imagePatch(container, image), nil
	})
}

// mergeQuantities 容器现在的值，再盖上要改的项
func mergeQuantities(current corev1.ResourceList, changed map[string]string) map[string]string {
	out := make(map[string]string, len(current)+len(changed))
	for k, q := range current {
		out[string(k)] = q.String()
	}
	for k, v := range changed {
		out[k] = v
	}
	return out
}

// findContainer Pod 模板里要有这个主容器（没有时 strategic merge 会新加一个，⛔ 不能这样）
func findContainer(pod *corev1.PodSpec, name string) (*corev1.Container, error) {
	for i := range pod.Containers {
		if pod.Containers[i].Name == name {
			return &pod.Containers[i], nil
		}
	}
	for i := range pod.InitContainers {
		if c := &pod.InitContainers[i]; c.Name == name && sdk.IsSidecar(c) {
			return nil, fmt.Errorf("%w：%s", sdk.ErrSidecarNotEditable, name)
		}
	}
	return nil, fmt.Errorf("container %s not found in the pod template", name)
}

// patchWorkload 对三种工作负载发 strategic merge patch
func (c *Client) patchWorkload(ctx context.Context, kind, namespace, name string, patch []byte) error {
	apps := c.clientset.AppsV1()
	var err error
	switch kind {
	case "Deployment":
		_, err = apps.Deployments(namespace).Patch(ctx, name, types.StrategicMergePatchType, patch, metav1.PatchOptions{})
	case "StatefulSet":
		_, err = apps.StatefulSets(namespace).Patch(ctx, name, types.StrategicMergePatchType, patch, metav1.PatchOptions{})
	case "DaemonSet":
		_, err = apps.DaemonSets(namespace).Patch(ctx, name, types.StrategicMergePatchType, patch, metav1.PatchOptions{})
	default:
		return unsupportedKind(kind)
	}
	return err
}

// imagePatch 只改一个容器镜像的 strategic merge patch（按容器名合并）。
// 由 json.Marshal 序列化，任何字段内容都只会是 JSON 字符串值，⛔ 不拼接。
func imagePatch(container, image string) patchBody {
	return templatePatch(map[string]any{"spec": map[string]any{
		"containers": []map[string]string{{"name": container, "image": image}},
	}})
}

// templatePatch 只改 Pod 模板的补丁
func templatePatch(template map[string]any) patchBody {
	return patchBody{"spec": map[string]any{"template": template}}
}

// SetWorkloadResources 改一个容器的 requests / limits，触发滚动更新。
// 容器必须存在；只写给出的项（strategic merge 按容器名合并，其它项保留）
func (c *Client) SetWorkloadResources(ctx context.Context, kind, namespace, name, container string, requests, limits map[string]string, guard command.WriteGuard) error {
	return c.writeWorkload(ctx, kind, namespace, name, guard, func(pod *corev1.PodSpec) (patchBody, error) {
		ct, err := findContainer(pod, container)
		if err != nil {
			return nil, err
		}
		// 改完的容器：上限不能低于申请（只改一边时，另一边是容器现在的值）
		if err := command.CheckLimitsCoverRequests(mergeQuantities(ct.Resources.Requests, requests), mergeQuantities(ct.Resources.Limits, limits)); err != nil {
			return nil, err
		}
		return resourcesPatch(container, requests, limits), nil
	})
}

// resourcesPatch 只改一个容器 resources 的 strategic merge patch
func resourcesPatch(container string, requests, limits map[string]string) patchBody {
	res := map[string]map[string]string{}
	if len(requests) > 0 {
		res["requests"] = requests
	}
	if len(limits) > 0 {
		res["limits"] = limits
	}
	return templatePatch(map[string]any{"spec": map[string]any{
		"containers": []map[string]any{{"name": container, "resources": res}},
	}})
}

// restartPatch 滚动重启用的 patch：改 Pod 模板的注解（与 kubectl rollout restart 相同的键）
func restartPatch(at time.Time) patchBody {
	return templatePatch(map[string]any{"metadata": map[string]any{
		"annotations": map[string]string{"kubectl.kubernetes.io/restartedAt": at.Format(time.RFC3339)},
	}})
}

// =============================================================================
// StatefulSet 操作
// =============================================================================

func (c *Client) ListStatefulSets(ctx context.Context, namespace string, opts sdk.ListOptions) ([]appsv1.StatefulSet, error) {
	listOpts := metav1.ListOptions{
		LabelSelector: opts.LabelSelector,
		FieldSelector: opts.FieldSelector,
		Limit:         opts.Limit,
	}
	list, err := c.clientset.AppsV1().StatefulSets(namespace).List(ctx, listOpts)
	if err != nil {
		return nil, err
	}
	return list.Items, nil
}

func (c *Client) GetStatefulSet(ctx context.Context, namespace, name string) (*appsv1.StatefulSet, error) {
	return c.clientset.AppsV1().StatefulSets(namespace).Get(ctx, name, metav1.GetOptions{})
}

// =============================================================================
// DaemonSet 操作
// =============================================================================

func (c *Client) ListDaemonSets(ctx context.Context, namespace string, opts sdk.ListOptions) ([]appsv1.DaemonSet, error) {
	listOpts := metav1.ListOptions{
		LabelSelector: opts.LabelSelector,
		FieldSelector: opts.FieldSelector,
		Limit:         opts.Limit,
	}
	list, err := c.clientset.AppsV1().DaemonSets(namespace).List(ctx, listOpts)
	if err != nil {
		return nil, err
	}
	return list.Items, nil
}

func (c *Client) GetDaemonSet(ctx context.Context, namespace, name string) (*appsv1.DaemonSet, error) {
	return c.clientset.AppsV1().DaemonSets(namespace).Get(ctx, name, metav1.GetOptions{})
}

// =============================================================================
// ReplicaSet 操作
// =============================================================================

func (c *Client) ListReplicaSets(ctx context.Context, namespace string, opts sdk.ListOptions) ([]appsv1.ReplicaSet, error) {
	listOpts := metav1.ListOptions{
		LabelSelector: opts.LabelSelector,
		FieldSelector: opts.FieldSelector,
		Limit:         opts.Limit,
	}
	list, err := c.clientset.AppsV1().ReplicaSets(namespace).List(ctx, listOpts)
	if err != nil {
		return nil, err
	}
	return list.Items, nil
}
