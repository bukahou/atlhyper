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
	"encoding/json"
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

// ScaleWorkload 经 Scale 子资源改副本数（Deployment / StatefulSet；DaemonSet 没有副本数）
func (c *Client) ScaleWorkload(ctx context.Context, kind, namespace, name string, replicas int32) error {
	apps := c.clientset.AppsV1()
	switch kind {
	case "Deployment":
		scale, err := apps.Deployments(namespace).GetScale(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		scale.Spec.Replicas = replicas
		_, err = apps.Deployments(namespace).UpdateScale(ctx, name, scale, metav1.UpdateOptions{})
		return err
	case "StatefulSet":
		scale, err := apps.StatefulSets(namespace).GetScale(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		scale.Spec.Replicas = replicas
		_, err = apps.StatefulSets(namespace).UpdateScale(ctx, name, scale, metav1.UpdateOptions{})
		return err
	}
	return unsupportedKind(kind)
}

// RestartWorkload 改 Pod 模板的 annotation 触发滚动更新
func (c *Client) RestartWorkload(ctx context.Context, kind, namespace, name string) error {
	patchData, err := restartPatch(time.Now())
	if err != nil {
		return err
	}
	return c.patchWorkload(ctx, kind, namespace, name, patchData)
}

// UpdateWorkloadImage 改一个容器的镜像，触发滚动更新
//
// container 必填：改哪个容器由调用方明确指定（参数在 command.UpdateImageParams 里校验）
func (c *Client) UpdateWorkloadImage(ctx context.Context, kind, namespace, name, container, image string) error {
	if err := c.requireContainer(ctx, kind, namespace, name, container); err != nil {
		return err
	}
	patchData, err := imagePatch(container, image)
	if err != nil {
		return err
	}
	return c.patchWorkload(ctx, kind, namespace, name, patchData)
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

// requireContainer Pod 模板里要有这个容器（没有时 strategic merge 会新加一个，⛔ 不能这样）
func (c *Client) requireContainer(ctx context.Context, kind, namespace, name, container string) error {
	_, err := c.findContainer(ctx, kind, namespace, name, container)
	return err
}

// findContainer Pod 模板里的这个容器
func (c *Client) findContainer(ctx context.Context, kind, namespace, name, container string) (*corev1.Container, error) {
	apps := c.clientset.AppsV1()
	var containers []corev1.Container
	switch kind {
	case "Deployment":
		d, err := apps.Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		containers = d.Spec.Template.Spec.Containers
	case "StatefulSet":
		ss, err := apps.StatefulSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		containers = ss.Spec.Template.Spec.Containers
	case "DaemonSet":
		ds, err := apps.DaemonSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		containers = ds.Spec.Template.Spec.Containers
	default:
		return nil, unsupportedKind(kind)
	}
	for i := range containers {
		if containers[i].Name == container {
			return &containers[i], nil
		}
	}
	return nil, fmt.Errorf("container %s not found in %s %s", container, kind, name)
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

// imagePatch 生成只改一个容器镜像的 strategic merge patch（按容器名合并）。
// 用 json.Marshal 生成，任何字段内容都只会是 JSON 字符串值，⛔ 不拼接。
func imagePatch(container, image string) ([]byte, error) {
	return json.Marshal(map[string]any{
		"spec": map[string]any{
			"template": map[string]any{
				"spec": map[string]any{
					"containers": []map[string]string{{"name": container, "image": image}},
				},
			},
		},
	})
}

// SetWorkloadResources 改一个容器的 requests / limits，触发滚动更新。
// 容器必须存在；只写给出的项（strategic merge 按容器名合并，其它项保留）
func (c *Client) SetWorkloadResources(ctx context.Context, kind, namespace, name, container string, requests, limits map[string]string) error {
	ct, err := c.findContainer(ctx, kind, namespace, name, container)
	if err != nil {
		return err
	}
	// 改完的容器：上限不能低于申请（只改一边时，另一边是容器现在的值）
	if err := command.CheckLimitsCoverRequests(mergeQuantities(ct.Resources.Requests, requests), mergeQuantities(ct.Resources.Limits, limits)); err != nil {
		return err
	}
	patchData, err := resourcesPatch(container, requests, limits)
	if err != nil {
		return err
	}
	return c.patchWorkload(ctx, kind, namespace, name, patchData)
}

// resourcesPatch 生成只改一个容器 resources 的 strategic merge patch（json.Marshal 生成，⛔ 不拼接）
func resourcesPatch(container string, requests, limits map[string]string) ([]byte, error) {
	res := map[string]map[string]string{}
	if len(requests) > 0 {
		res["requests"] = requests
	}
	if len(limits) > 0 {
		res["limits"] = limits
	}
	return json.Marshal(map[string]any{
		"spec": map[string]any{
			"template": map[string]any{
				"spec": map[string]any{
					"containers": []map[string]any{{"name": container, "resources": res}},
				},
			},
		},
	})
}

// restartPatch 生成滚动重启用的 patch：改 Pod 模板的注解（与 kubectl rollout restart 相同的键）
func restartPatch(at time.Time) ([]byte, error) {
	return json.Marshal(map[string]any{
		"spec": map[string]any{
			"template": map[string]any{
				"metadata": map[string]any{
					"annotations": map[string]string{"kubectl.kubernetes.io/restartedAt": at.Format(time.RFC3339)},
				},
			},
		},
	})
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
