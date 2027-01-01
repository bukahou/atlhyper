package tools

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 失联关闭的事件：行里带关闭原因与「不算恢复」，模型不把关闭时刻当恢复时刻
func TestIncidentRow_LostClosed(t *testing.T) {
	at := time.Date(2026, 11, 26, 5, 31, 0, 0, time.UTC)
	lost := &aiops.Incident{ID: "inc-1", State: aiops.StateStable, StartedAt: at.Add(-31 * time.Minute), ResolvedAt: &at, CloseReason: aiops.CloseReasonStale, DurationS: 1860}
	row := incidentRow(lost)
	if row["closeReason"] != aiops.CloseReasonStale || row["recovered"] != false {
		t.Errorf("失联关闭：%v %v", row["closeReason"], row["recovered"])
	}
	// 对照：观察期满关闭的算恢复；还在异常中的不带关闭原因
	ok := &aiops.Incident{ID: "inc-2", State: aiops.StateStable, StartedAt: at, ResolvedAt: &at, CloseReason: aiops.CloseReasonRecovered, DurationS: 600}
	if row := incidentRow(ok); row["closeReason"] != aiops.CloseReasonRecovered || row["recovered"] != true {
		t.Errorf("观察期满关闭：%v %v", row["closeReason"], row["recovered"])
	}
	live := &aiops.Incident{ID: "inc-3", State: aiops.StateIncident, StartedAt: at}
	if row := incidentRow(live); row["recovered"] != false {
		t.Errorf("进行中：%v", row["recovered"])
	}
	if _, has := incidentRow(live)["closeReason"]; has {
		t.Errorf("没关闭的不带关闭原因")
	}
}
