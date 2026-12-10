package k8s

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/sdk"

	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func i32(v int32) *int32 { return &v }

func TestConvertHPA(t *testing.T) {
	at := metav1.NewTime(time.Date(2026, 12, 5, 1, 2, 3, 0, time.FixedZone("JST", 9*3600)))
	q := resource.MustParse("180m")
	h := &autoscalingv2.HorizontalPodAutoscaler{
		ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "checkout"},
		Spec: autoscalingv2.HorizontalPodAutoscalerSpec{
			ScaleTargetRef: autoscalingv2.CrossVersionObjectReference{Kind: "Deployment", Name: "checkout", APIVersion: "apps/v1"},
			MinReplicas:    i32(2), MaxReplicas: 8,
			Metrics: []autoscalingv2.MetricSpec{
				{Type: autoscalingv2.ResourceMetricSourceType, Resource: &autoscalingv2.ResourceMetricSource{Name: corev1.ResourceCPU,
					Target: autoscalingv2.MetricTarget{Type: autoscalingv2.AverageValueMetricType, AverageValue: &q}}},
				{Type: autoscalingv2.ResourceMetricSourceType, Resource: &autoscalingv2.ResourceMetricSource{Name: corev1.ResourceMemory,
					Target: autoscalingv2.MetricTarget{Type: autoscalingv2.UtilizationMetricType, AverageUtilization: i32(80)}}},
				{Type: autoscalingv2.PodsMetricSourceType, Pods: &autoscalingv2.PodsMetricSource{Metric: autoscalingv2.MetricIdentifier{Name: "rps"},
					Target: autoscalingv2.MetricTarget{Type: autoscalingv2.AverageValueMetricType, AverageValue: resource.NewQuantity(100, resource.DecimalSI)}}},
				{Type: autoscalingv2.ObjectMetricSourceType, Object: &autoscalingv2.ObjectMetricSource{Metric: autoscalingv2.MetricIdentifier{Name: "queue"},
					Target: autoscalingv2.MetricTarget{Type: autoscalingv2.ValueMetricType, Value: resource.NewQuantity(30, resource.DecimalSI)}}},
				{Type: autoscalingv2.ExternalMetricSourceType, External: &autoscalingv2.ExternalMetricSource{Metric: autoscalingv2.MetricIdentifier{Name: "sqs"},
					Target: autoscalingv2.MetricTarget{Type: autoscalingv2.AverageValueMetricType, AverageValue: resource.NewQuantity(5, resource.DecimalSI)}}},
				{Type: autoscalingv2.ContainerResourceMetricSourceType, ContainerResource: &autoscalingv2.ContainerResourceMetricSource{Name: corev1.ResourceCPU, Container: "app",
					Target: autoscalingv2.MetricTarget{Type: autoscalingv2.UtilizationMetricType, AverageUtilization: i32(60)}}},
			},
		},
		Status: autoscalingv2.HorizontalPodAutoscalerStatus{CurrentReplicas: 3, DesiredReplicas: 4, LastScaleTime: &at,
			Conditions: []autoscalingv2.HorizontalPodAutoscalerCondition{
				{Type: autoscalingv2.AbleToScale, Status: corev1.ConditionTrue, Reason: "ReadyForNewScale"},
				{Type: autoscalingv2.ScalingLimited, Status: corev1.ConditionFalse, Reason: "DesiredWithinRange"},
			}},
	}
	got := ConvertHPA(h)
	if got.Namespace != "shop" || got.Name != "checkout" || got.TargetKind != "Deployment" || got.TargetName != "checkout" ||
		got.MinReplicas != 2 || got.MaxReplicas != 8 || got.CurrentReplicas != 3 || got.DesiredReplicas != 4 {
		t.Errorf("基本字段：%+v", got)
	}
	if got.LastScaleTime == nil || !got.LastScaleTime.Equal(at.Time) || got.LastScaleTime.Location() != time.UTC {
		t.Errorf("上次调整时刻（UTC）：%v", got.LastScaleTime)
	}
	want := []string{"Resource cpu AverageValue 180m", "Resource memory Utilization 80%", "Pods rps AverageValue 100",
		"Object queue Value 30", "External sqs AverageValue 5", "ContainerResource cpu Utilization 60%"}
	if len(got.Metrics) != len(want) {
		t.Fatalf("指标：%+v", got.Metrics)
	}
	for i, m := range got.Metrics {
		if s := m.Type + " " + m.Name + " " + m.TargetType + " " + m.Target; s != want[i] {
			t.Errorf("第 %d 个指标：%q，want %q", i, s, want[i])
		}
	}
	if len(got.Conditions) != 2 || !got.Conditions[0].Status || got.Conditions[0].Type != "AbleToScale" || got.Conditions[1].Status || got.Conditions[1].Reason != "DesiredWithinRange" {
		t.Errorf("状态条件：%+v", got.Conditions)
	}

	bare := ConvertHPA(&autoscalingv2.HorizontalPodAutoscaler{Spec: autoscalingv2.HorizontalPodAutoscalerSpec{MaxReplicas: 3}})
	if bare.MinReplicas != 1 || bare.LastScaleTime != nil || bare.Metrics == nil || bare.Conditions == nil {
		t.Errorf("没写最少副本按 1、从没调过、空数组：%+v", bare)
	}
}

type hpaClient struct {
	sdk.K8sClient
	items []autoscalingv2.HorizontalPodAutoscaler
	err   error
}

func (c hpaClient) ListHorizontalPodAutoscalers(context.Context) ([]autoscalingv2.HorizontalPodAutoscaler, error) {
	return c.items, c.err
}

// 读 HPA 被拒绝：返回错误（快照把这一类记为没采到），⛔ 不当成没有 HPA
func TestHPARepository_List(t *testing.T) {
	forbidden := apierrors.NewForbidden(schema.GroupResource{Group: "autoscaling", Resource: "horizontalpodautoscalers"}, "", errors.New("no rbac"))
	if got, err := NewHPARepository(hpaClient{err: forbidden}).List(context.Background()); err == nil || got != nil {
		t.Errorf("被拒绝时返回错误：%v %v", got, err)
	}
	got, err := NewHPARepository(hpaClient{items: []autoscalingv2.HorizontalPodAutoscaler{}}).List(context.Background())
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("没有 HPA 时是空数组：%#v %v", got, err)
	}
}
