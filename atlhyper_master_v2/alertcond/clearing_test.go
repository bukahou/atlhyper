package alertcond

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// 打不开开的事件：还打不开时不算回落；打得开了算回落（回到线内的时刻、再保持 ProbeRecoverSeconds 进入恢复观察）；
// 进了恢复观察不再算；别的事件号、别的对象不算
func TestClearingOf_ProbeIncident(t *testing.T) {
	h, probes, _ := builtinHarness(t, down(3))
	h.advance(0)
	tr := h.sink.transitions[1]
	if _, _, ok := h.svc.ClearingOf(tr.ClusterID, tr.SubjectKey, tr.IncidentID); ok {
		t.Fatal("还打不开时不算回落")
	}
	probes.statuses = []model.ProbeHostStatus{up()}
	h.advance(30 * time.Second)
	clearedAt := h.clock
	h.advance(90 * time.Second)
	since, confirmAt, ok := h.svc.ClearingOf(tr.ClusterID, tr.SubjectKey, tr.IncidentID)
	if !ok || !since.Equal(clearedAt) || !confirmAt.Equal(clearedAt.Add(probeRecover)) {
		t.Fatalf("回落：ok=%v since=%v confirmAt=%v，want %v / %v", ok, since, confirmAt, clearedAt, clearedAt.Add(probeRecover))
	}
	if _, _, ok := h.svc.ClearingOf(tr.ClusterID, tr.SubjectKey, "inc-other"); ok {
		t.Error("别的事件号不算")
	}
	if _, _, ok := h.svc.ClearingOf(tr.ClusterID, "other/subject", tr.IncidentID); ok {
		t.Error("别的对象不算")
	}
	h.advance(probeRecover)
	if _, _, ok := h.svc.ClearingOf(tr.ClusterID, tr.SubjectKey, tr.IncidentID); ok {
		t.Error("进了恢复观察不再算回落")
	}
}
