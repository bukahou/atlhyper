package query

import (
	"context"
	"testing"
	"time"

	"AtlHyper/model/apm"
)

func TestHistoryQuery_NotWired(t *testing.T) {
	q := NewHistoryQuery(nil)
	if _, err := q.MachineHistory(context.Background(), "c1", "node-1", time.Time{}, time.Time{}); err == nil {
		t.Error("机器：没有接上要说出来")
	}
	if _, err := q.ServiceHistory(context.Background(), "c1", "checkout", apm.ServiceScope{}, time.Time{}, time.Time{}); err == nil {
		t.Error("服务：没有接上要说出来")
	}
}
