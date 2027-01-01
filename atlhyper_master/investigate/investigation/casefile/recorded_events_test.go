package casefile

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/store/database"
)

// 事件进行期间记下的成员 K8s 事件进上下文：持久化 Warning 没有的（含 Normal）接在后面；同一对象同一原因已有持久化行的不重复；
// 窗口外的不列。对照：没有记下的时，这一节与改版前逐字相同
func TestAssembleIncidentContext_RecordedEvents(t *testing.T) {
	t0 := time.Date(2026, 10, 14, 18, 21, 34, 0, time.UTC)
	inc := &database.AIOpsIncident{ID: "inc-1", ClusterID: "c", State: "recovery", RootCause: "ns/pod/p", StartedAt: t0}
	base := casefiletest.MockIncidentRepo{
		Incident: inc,
		Entities: []*database.AIOpsIncidentEntity{{IncidentID: "inc-1", EntityKey: "ns/pod/p", Role: "root_cause"}},
		Timeline: []*database.AIOpsIncidentTimeline{{Timestamp: t0.Add(17 * time.Minute), EventType: "recovery_started"}},
	}
	reader := &fakeEventReader{rows: map[string][]*database.ClusterEvent{"Pod|ns|p": {
		evRow("Pod", "ns", "p", "BackOff", t0, t0.Add(2*time.Minute), 6),
	}}}

	plain := base
	e0 := &Sources{IncidentRepo: &plain}
	e0.Events = reader
	ev0, err := e0.AssembleIncidentContext(context.Background(), "inc-1")
	if err != nil {
		t.Fatal(err)
	}
	before := ev0.PromptContext(0).K8sEvents
	if want := renderEvents(ev0.events, len(ev0.events), false, t0.Location()); before != want {
		t.Errorf("没有记下的：与改版前一样\n got %q\nwant %q", before, want)
	}

	withRecorded := base
	withRecorded.K8sEvents = []*database.AIOpsIncidentK8sEvent{
		{IncidentID: "inc-1", InvolvedKind: "Pod", Namespace: "ns", Name: "p", Type: "Normal", Reason: "Pulling", Message: `Pulling image "registry.example.com/pause:3.10"`, FirstAt: t0, LastAt: t0.Add(time.Minute), Count: 6},
		{IncidentID: "inc-1", InvolvedKind: "Pod", Namespace: "ns", Name: "p", Type: "Warning", Reason: "BackOff", Message: "Back-off", FirstAt: t0, LastAt: t0.Add(2 * time.Minute), Count: 6},
		{IncidentID: "inc-1", InvolvedKind: "Pod", Namespace: "ns", Name: "p", Type: "Normal", Reason: "Scheduled", FirstAt: t0.Add(-3 * time.Hour), LastAt: t0.Add(-3 * time.Hour), Count: 1},
	}
	e := &Sources{IncidentRepo: &withRecorded}
	e.Events = reader
	ev, err := e.AssembleIncidentContext(context.Background(), "inc-1")
	if err != nil {
		t.Fatal(err)
	}
	got := ev.PromptContext(0).K8sEvents
	if !strings.HasPrefix(got, before) || !strings.Contains(got, "事件进行期间记下的") || !strings.Contains(got, "Normal Pulling（累计 6 次") || !strings.Contains(got, "pause:3.10") {
		t.Errorf("记下的 Pulling 接在后面：\n%s", got)
	}
	if strings.Contains(got, "Warning BackOff") || strings.Contains(got, "Scheduled") {
		t.Errorf("持久化里已有的不重复、窗口外的不列：\n%s", got)
	}
}
