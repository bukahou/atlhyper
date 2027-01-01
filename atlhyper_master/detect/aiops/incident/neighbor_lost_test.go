package incident

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 前一起因失联关闭：不知道它什么时候结束，前后之间稳定了多久也不给；观察期满关闭的照常给
func TestNeighborOf_LostClosed(t *testing.T) {
	t0 := time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC)
	closed := t0.Add(time.Hour)
	row := &database.AIOpsIncident{ID: "inc-1", State: "stable", StartedAt: t0, ResolvedAt: &closed, DurationS: 3600, CloseReason: aiops.CloseReasonRecovered}
	if n := neighborOf(row, t0.Add(3*time.Hour)); n.EndedAt == nil || n.GapSeconds == nil || *n.GapSeconds != 7200 {
		t.Errorf("对照：%+v", n)
	}
	row.CloseReason = aiops.CloseReasonStale
	if n := neighborOf(row, t0.Add(3*time.Hour)); n.EndedAt != nil || n.GapSeconds != nil {
		t.Errorf("失联关闭的不给结束时刻与间隔：%+v", n)
	}
}
