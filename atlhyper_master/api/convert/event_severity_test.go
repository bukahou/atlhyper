package convert

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
)

// 严重程度由后端定：Warning 里会直接导致故障的原因判为 critical；前端只按它上色
func TestEventSeverity(t *testing.T) {
	cases := []struct {
		eventType, reason string
		want              string
	}{
		{"Warning", "OOMKilling", model.EventSeverityCritical},
		{"Warning", "CrashLoopBackOff", model.EventSeverityCritical},
		{"Warning", "BackOff", model.EventSeverityWarning},
		{"Normal", "Scheduled", model.EventSeverityInfo},
		{"Normal", "OOMKilling", model.EventSeverityInfo}, // 只有 Warning 才升级
		{"Error", "Anything", model.EventSeverityError},
	}
	for _, c := range cases {
		if got := eventSeverity(c.eventType, c.reason); got != c.want {
			t.Errorf("eventSeverity(%q, %q) = %q, want %q", c.eventType, c.reason, got, c.want)
		}
	}
}

func TestEventCardsOf(t *testing.T) {
	rows := EventLogs([]cluster.Event{
		{Type: "Warning", Reason: "OOMKilling", InvolvedObject: kube.ResourceRef{Kind: "Pod"}},
		{Type: "Warning", Reason: "BackOff", InvolvedObject: kube.ResourceRef{Kind: "Pod"}},
		{Type: "Normal", Reason: "Scheduled", InvolvedObject: kube.ResourceRef{Kind: "Node"}},
	}, "c1")
	cards := EventCardsOf(rows)
	if cards.Critical != 1 || cards.Warning != 1 || cards.Info != 1 {
		t.Errorf("cards = %+v", cards)
	}
}
