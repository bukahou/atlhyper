package query

import (
	"strings"
	"testing"
	"time"
)

// 按 TraceId 取 span 都限在这条链路的时间段里；索引表里没有时退回保留期
func TestTraceWindow(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	start, end := now.Add(-3*time.Hour), now.Add(-3*time.Hour+2*time.Second)
	if from, to := windowOf(start, end, now); !from.Equal(start.Add(-time.Minute)) || !to.Equal(end.Add(time.Minute)) {
		t.Errorf("有起止时间：%v ~ %v", from, to)
	}
	if from, to := windowOf(time.Unix(0, 0), time.Unix(0, 0), now); !from.Equal(now.Add(-7*24*time.Hour)) || !to.Equal(now) {
		t.Errorf("没有这条链路：%v ~ %v", from, to)
	}
	for _, withContent := range []bool{false, true} {
		if q := buildGenAICallSpansQuery(withContent); !strings.Contains(q, "Timestamp >= ? AND Timestamp <= ?") {
			t.Errorf("一次调用的每一段要限时间：%s", q)
		}
	}
}
