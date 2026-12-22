// converter_event.go Event → cluster.Event：两代事件接口的时刻与次数写在不同字段里，这里统一。

package k8s

import (
	"time"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"

	corev1 "k8s.io/api/core/v1"
)

// =============================================================================
// Event 转换
// =============================================================================

// ConvertEvent 转换 K8s Event 到 model_v3
func ConvertEvent(k8sEvent *corev1.Event) cluster.Event {
	event := cluster.Event{
		CommonMeta: buildCommonMeta(
			string(k8sEvent.UID),
			k8sEvent.Name,
			k8sEvent.Namespace,
			"Event",
			nil,
			k8sEvent.CreationTimestamp.Time,
		),
		Type:    k8sEvent.Type,
		Reason:  k8sEvent.Reason,
		Message: k8sEvent.Message,
		Count:   eventCount(k8sEvent),
		Source:  k8sEvent.Source.Component,
		InvolvedObject: model_v3.ResourceRef{
			Kind:       k8sEvent.InvolvedObject.Kind,
			Name:       k8sEvent.InvolvedObject.Name,
			Namespace:  k8sEvent.InvolvedObject.Namespace,
			UID:        string(k8sEvent.InvolvedObject.UID),
			APIVersion: k8sEvent.InvolvedObject.APIVersion,
		},
	}

	event.NodeName = k8sEvent.Source.Host
	event.FirstTimestamp, event.LastTimestamp = eventTimes(k8sEvent)
	return event
}

// eventTimes 首次与最近一次。新式事件（events.k8s.io 写入，如调度器的 Scheduled）不填 first/lastTimestamp，
// 时间在 eventTime，反复出现的最近一次在 series.lastObservedTime；都没有时退到对象的创建时间
func eventTimes(e *corev1.Event) (first, last time.Time) {
	switch {
	case !e.FirstTimestamp.IsZero():
		first = e.FirstTimestamp.Time
	case !e.EventTime.IsZero():
		first = e.EventTime.Time
	default:
		first = e.CreationTimestamp.Time
	}
	switch {
	case !e.LastTimestamp.IsZero():
		last = e.LastTimestamp.Time
	case e.Series != nil && !e.Series.LastObservedTime.IsZero():
		last = e.Series.LastObservedTime.Time
	default:
		last = first
	}
	return first, last
}

// eventCount 发生次数。新式事件的 count 为 0：反复出现的次数在 series.count，没有 series 的就是 1 次
func eventCount(e *corev1.Event) int32 {
	switch {
	case e.Count > 0:
		return e.Count
	case e.Series != nil && e.Series.Count > 0:
		return e.Series.Count
	default:
		return 1
	}
}
