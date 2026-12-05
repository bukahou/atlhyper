package k8s

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/cluster"

	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
)

// hpaRepository HPA 仓库实现
type hpaRepository struct {
	client sdk.K8sClient
}

// NewHPARepository 创建 HPA 仓库
func NewHPARepository(client sdk.K8sClient) repository.HPARepository {
	return &hpaRepository{client: client}
}

// List 所有命名空间的 HPA。读失败（含没有读权限）时返回错误，由快照把这一类记为没采到：
// 当成空会让 Master 把每次扩缩容都判成手动
func (r *hpaRepository) List(ctx context.Context) ([]cluster.HorizontalPodAutoscaler, error) {
	items, err := r.client.ListHorizontalPodAutoscalers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list horizontalpodautoscalers: %w", err)
	}
	out := make([]cluster.HorizontalPodAutoscaler, 0, len(items))
	for i := range items {
		out = append(out, ConvertHPA(&items[i]))
	}
	return out, nil
}

// ConvertHPA autoscaling/v2 的 HPA → 模型（没写 minReplicas 时按 K8s 的默认 1）
func ConvertHPA(h *autoscalingv2.HorizontalPodAutoscaler) cluster.HorizontalPodAutoscaler {
	out := cluster.HorizontalPodAutoscaler{
		Namespace: h.Namespace, Name: h.Name,
		TargetKind: h.Spec.ScaleTargetRef.Kind, TargetName: h.Spec.ScaleTargetRef.Name,
		MinReplicas: 1, MaxReplicas: h.Spec.MaxReplicas,
		CurrentReplicas: h.Status.CurrentReplicas, DesiredReplicas: h.Status.DesiredReplicas,
		Metrics: []cluster.HPAMetric{}, Conditions: []cluster.HPACondition{},
	}
	if h.Spec.MinReplicas != nil {
		out.MinReplicas = *h.Spec.MinReplicas
	}
	if t := h.Status.LastScaleTime; t != nil {
		at := t.Time.UTC()
		out.LastScaleTime = &at
	}
	for _, m := range h.Spec.Metrics {
		out.Metrics = append(out.Metrics, hpaMetricOf(m))
	}
	for _, c := range h.Status.Conditions {
		out.Conditions = append(out.Conditions, cluster.HPACondition{Type: string(c.Type), Status: c.Status == corev1.ConditionTrue, Reason: c.Reason})
	}
	return out
}

// hpaMetricOf 一条指标：资源类写资源名，其余写指标名；目标按写法取值
func hpaMetricOf(m autoscalingv2.MetricSpec) cluster.HPAMetric {
	out := cluster.HPAMetric{Type: string(m.Type)}
	var target *autoscalingv2.MetricTarget
	switch {
	case m.Resource != nil:
		out.Name, target = string(m.Resource.Name), &m.Resource.Target
	case m.ContainerResource != nil:
		out.Name, target = string(m.ContainerResource.Name), &m.ContainerResource.Target
	case m.Pods != nil:
		out.Name, target = m.Pods.Metric.Name, &m.Pods.Target
	case m.Object != nil:
		out.Name, target = m.Object.Metric.Name, &m.Object.Target
	case m.External != nil:
		out.Name, target = m.External.Metric.Name, &m.External.Target
	}
	if target == nil {
		return out
	}
	out.TargetType = string(target.Type)
	switch {
	case target.Type == autoscalingv2.UtilizationMetricType && target.AverageUtilization != nil:
		out.Target = fmt.Sprintf("%d%%", *target.AverageUtilization)
	case target.AverageValue != nil:
		out.Target = target.AverageValue.String()
	case target.Value != nil:
		out.Target = target.Value.String()
	}
	return out
}
