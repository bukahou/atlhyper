package aiops

import (
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

var recentAt = time.Date(2026, 1, 5, 9, 15, 0, 0, time.UTC)

// minutesUpTo 到 recentAt 为止各分钟 n 个请求，各失败几个，都是 ms 毫秒
func minutesUpTo(t *testing.T, n int64, ms int64, failed ...int64) (row apm.APMService) {
	t.Helper()
	for i, k := range failed {
		at := recentAt.Add(-time.Duration(len(failed)-i) * time.Minute).Unix()
		one, err := apm.MinutesFromSums([]uint64{uint64(at / 60)}, []uint64{uint64(k)}, []uint64{uint64(n * ms * 1e6)}, []uint64{apm.MinuteLatencyKey(at, uint64(ms*1e6))}, []uint64{uint64(n)})
		if err != nil {
			t.Fatal(err)
		}
		row.Minutes = append(row.Minutes, one[0])
		row.SpanCount, row.ErrorCount = row.SpanCount+n, row.ErrorCount+k
	}
	row.SuccessRate, row.P99Ms = 1-float64(row.ErrorCount)/float64(row.SpanCount), float64(ms)
	return row
}

func TestRecentServices(t *testing.T) {
	broken := []int64{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 30, 30, 30}
	healed := []int64{30, 30, 30, 30, 30, 30, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	for _, c := range []struct {
		name            string
		n               int64
		failed          []int64
		requests, fails int64
	}{
		{"刚坏三分钟：看最近五分钟的", 60, broken, 300, 90},
		{"好了九分钟：不再挂着前面坏的", 60, healed, 300, 0},
		{"请求少，五分钟不够、看十分钟", 15, broken, 150, 90},
		{"请求再少：看整个窗口", 4, []int64{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 2, 2, 2}, 60, 6},
		{"差的那点碰巧也会有：看整个窗口的", 60, []int64{1, 0, 0, 0, 1, 0, 0, 1, 0, 0, 0, 1, 1, 0, 1}, 900, 6},
	} {
		row := minutesUpTo(t, c.n, 20, c.failed...)
		in := &cluster.OTelSnapshot{APMServicesAt: recentAt, APMServices: []apm.APMService{row}}
		got := RecentServices(in).APMServices[0]
		if got.SpanCount != c.requests || got.ErrorCount != c.fails {
			t.Errorf("%s：%d 个请求 %d 个失败，应为 %d、%d", c.name, got.SpanCount, got.ErrorCount, c.requests, c.fails)
		}
		if in.APMServices[0].SpanCount != row.SpanCount {
			t.Errorf("%s：改了原来那一份", c.name)
		}
		old := &cluster.OTelSnapshot{APMServices: []apm.APMService{{SpanCount: 9}}}
		if RecentServices(old) != old {
			t.Error("旧版 Agent 的原样")
		}
	}
}
