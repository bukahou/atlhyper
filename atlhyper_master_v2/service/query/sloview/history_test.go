package sloview

import (
	"testing"
	"time"
)

func TestMergeByTime_SortedMerged(t *testing.T) {
	t0 := time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	// 乱序；第 5 分钟有两个后端服务
	pts := []historyPoint{
		{at: at(10), total: 100, avail: 98, p95: 300, rps: 1},
		{at: at(0), total: 100, avail: 100, p95: 100, rps: 1},
		{at: at(5), total: 50, avail: 100, p95: 200, rps: 0.5},
		{at: at(5), total: 50, avail: 100, p95: 400, rps: 0.5},
	}
	got := mergeByTime(pts)
	if len(got) != 3 {
		t.Fatalf("同一时刻合成一点：%d 点 %+v", len(got), got)
	}
	for i := 1; i < len(got); i++ {
		if !got[i-1].at.Before(got[i].at) {
			t.Fatalf("按时间从早到晚：%v", got)
		}
	}
	if m := got[1]; m.rps != 1 || m.p95 != 300 || m.avail != 100 || m.total != 100 {
		t.Errorf("合并：请求量相加、P95 按请求数加权：%+v", m)
	}
	if s := stepOf(got); s != 5*time.Minute {
		t.Errorf("一格 5 分钟：%v", s)
	}
}
