package cluster

import (
	"slices"
	"strings"
	"time"
)

// StaleKindHPAs 快照采集器里 HPA 那一类的名字（StaleKinds 里出现它 = 这一轮没采到）
const StaleKindHPAs = "hpas"

// HorizontalPodAutoscaler 一个 HPA（autoscaling/v2）：管哪个工作负载、副本数的上下限、现在与想要的副本数、上次调整的时刻
type HorizontalPodAutoscaler struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	// TargetKind / TargetName scaleTargetRef（同命名空间）
	TargetKind string `json:"targetKind"`
	TargetName string `json:"targetName"`
	// MinReplicas 没写时按 K8s 的默认 1
	MinReplicas     int32 `json:"minReplicas"`
	MaxReplicas     int32 `json:"maxReplicas"`
	CurrentReplicas int32 `json:"currentReplicas"`
	DesiredReplicas int32 `json:"desiredReplicas"`
	// LastScaleTime HPA 上次改副本数的时刻（status.lastScaleTime，秒精度）；从没调过为 nil
	LastScaleTime *time.Time     `json:"lastScaleTime,omitempty"`
	Metrics       []HPAMetric    `json:"metrics"`
	Conditions    []HPACondition `json:"conditions"`
}

// HPAMetric 按什么扩缩：类型（Resource / ContainerResource / Pods / Object / External）、指标或资源名、目标的写法与值
type HPAMetric struct {
	Type       string `json:"type"`
	Name       string `json:"name"`
	TargetType string `json:"targetType"` // Utilization / AverageValue / Value
	Target     string `json:"target"`     // Utilization 写成「80%」，其余是数量（如 180m）
}

// HPACondition HPA 的状态条件（AbleToScale / ScalingActive / ScalingLimited）
type HPACondition struct {
	Type   string `json:"type"`
	Status bool   `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// HPAFor 这个工作负载归哪个 HPA 管（按 scaleTargetRef 找，类型不分大小写）；几个 HPA 指着同一个对象时取上次调整最晚的；没有返回 nil
func (s *ClusterSnapshot) HPAFor(kind, namespace, name string) *HorizontalPodAutoscaler {
	var found *HorizontalPodAutoscaler
	for i := range s.HPAs {
		h := &s.HPAs[i]
		if h.Namespace != namespace || h.TargetName != name || !strings.EqualFold(h.TargetKind, kind) {
			continue
		}
		if found == nil || laterScale(h.LastScaleTime, found.LastScaleTime) {
			found = h
		}
	}
	return found
}

// HPAsCollected 这份快照里的 HPA 可以当真：Agent 带了这一类（旧版 Agent 不带，解出来是 nil；新版没有 HPA 时是空数组）且这一轮采到了
func (s *ClusterSnapshot) HPAsCollected() bool {
	return s.HPAs != nil && !slices.ContainsFunc(s.StaleKinds, func(k StaleKind) bool { return k.Kind == StaleKindHPAs })
}

func laterScale(a, b *time.Time) bool {
	return a != nil && (b == nil || a.After(*b))
}
