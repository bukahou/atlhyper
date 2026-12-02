package sloview

import (
	"testing"
	"time"
)

func TestBuildHistory_SortedMergedCumulative(t *testing.T) {
	t0 := time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	// 乱序；第 5 分钟有两个后端服务
	pts := []historyPoint{
		{at: at(10), total: 100, avail: 98, p95: 300, rps: 1},
		{at: at(0), total: 100, avail: 100, p95: 100, rps: 1},
		{at: at(5), total: 50, avail: 100, p95: 200, rps: 0.5},
		{at: at(5), total: 50, avail: 100, p95: 400, rps: 0.5},
	}
	got := buildHistory(pts, 99)
	if len(got) != 3 {
		t.Fatalf("同一时刻合成一点：%d 点 %+v", len(got), got)
	}
	for i := 1; i < len(got); i++ {
		if got[i-1].Timestamp >= got[i].Timestamp {
			t.Fatalf("按时间从早到晚：%v", got)
		}
	}
	if m := got[1]; m.RPS != 1 || m.P95Latency != 300 || m.Availability != 100 {
		t.Errorf("合并：请求量相加、P95 按请求数加权：%+v", m)
	}
	// 累计：前两点 200 个全成功 → 100%；第三点后 300 个里坏 2 个 → 可用性 99.33%，目标 99% 时预算剩 33%
	if got[0].ErrorBudget != 100 || got[1].ErrorBudget != 100 {
		t.Errorf("没有失败时预算没动：%v %v", got[0].ErrorBudget, got[1].ErrorBudget)
	}
	if b := got[2].ErrorBudget; b < 33 || b > 34 {
		t.Errorf("预算是从开始到这一点累计的，不是这一格单独算（单算是 -100）：%v", b)
	}
}

func TestBuildHistory_Empty(t *testing.T) {
	if got := buildHistory(nil, 99); got == nil || len(got) != 0 {
		t.Errorf("没有点时是空数组：%v", got)
	}
}
