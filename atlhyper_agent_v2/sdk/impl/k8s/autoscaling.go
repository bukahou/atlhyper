// Package k8s K8sClient 接口的具体实现
//
// autoscaling.go - autoscaling/v2 资源操作（HPA 只读）
package k8s

import (
	"context"

	autoscalingv2 "k8s.io/api/autoscaling/v2"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ListHorizontalPodAutoscalers 所有命名空间的 HPA
func (c *Client) ListHorizontalPodAutoscalers(ctx context.Context) ([]autoscalingv2.HorizontalPodAutoscaler, error) {
	list, err := c.clientset.AutoscalingV2().HorizontalPodAutoscalers("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	return list.Items, nil
}
