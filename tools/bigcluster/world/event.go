package world

import (
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

type eventSlot struct {
	id, pod int
	at      time.Time
	podName string
}

var eventReasons = []struct{ kind, reason, message string }{
	{"Normal", "Scheduled", "Successfully assigned %s to a node"},
	{"Normal", "Pulled", "Container image for %s already present on machine"},
	{"Normal", "Created", "Created container: app in %s"},
	{"Normal", "Started", "Started container app in %s"},
	{"Warning", "Unhealthy", "Readiness probe failed for %s: HTTP probe failed with statuscode: 503"},
}

// addEvent 添一条，丢掉它一小时之前的（拿着写锁调，或还没有别人在用时调）
func (w *World) addEvent(at time.Time) {
	pod := (w.nextEvent / len(eventReasons) * 37) % len(w.pods)
	w.events = append(w.events, eventSlot{id: w.nextEvent, pod: pod, at: at, podName: w.pods[pod].name()})
	w.nextEvent++
	drop := 0
	for drop < len(w.events) && w.events[drop].at.Before(at.Add(-time.Hour)) {
		drop++
	}
	w.events = w.events[drop:]
}

// Events 最近一小时的事件
func (w *World) Events() (out []*corev1.Event) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	for _, e := range w.events {
		o, r, at := w.pods[e.pod].owner, eventReasons[e.id%len(eventReasons)], metav1.NewTime(e.at.Truncate(time.Second))
		out = append(out, &corev1.Event{
			ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("%s.%016x", e.podName, e.id), Namespace: o.namespace, UID: types.UID(uid(11, e.id, 0)), ResourceVersion: fmt.Sprint(900000 + e.id), CreationTimestamp: at,
				ManagedFields: []metav1.ManagedFieldsEntry{{Manager: "kubelet", Operation: metav1.ManagedFieldsOperationUpdate, APIVersion: "v1", Time: &at, FieldsType: "FieldsV1", FieldsV1: &metav1.FieldsV1{Raw: []byte(`{"f:count":{},"f:firstTimestamp":{},"f:involvedObject":{},"f:lastTimestamp":{},"f:message":{},"f:reason":{},"f:reportingComponent":{},"f:reportingInstance":{},"f:source":{"f:component":{},"f:host":{}},"f:type":{}}`)}}}},
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", APIVersion: "v1", Namespace: o.namespace, Name: e.podName, UID: types.UID(uid(1, e.pod, 0)), FieldPath: "spec.containers{app}"},
			Type:           r.kind, Reason: r.reason, Message: fmt.Sprintf(r.message, o.namespace+"/"+e.podName), Count: 1, FirstTimestamp: at, LastTimestamp: at,
			Source: corev1.EventSource{Component: "kubelet", Host: NodeName(w.pods[e.pod].node)}, ReportingController: "kubelet", ReportingInstance: NodeName(w.pods[e.pod].node),
		})
	}
	return out
}
