package sloview

import (
	"testing"
	"time"
)

// 预算曲线每一点 = 到那一刻为止、目标窗口里的剩余预算（滚动），不是从查看窗口开头累计；
// 查看窗口只决定看哪一段；最后一点（现在）与表里按目标窗口算的那个数相同
func TestRollingBudget(t *testing.T) {
	now := time.Date(2026, 12, 6, 4, 30, 0, 0, time.UTC)
	step := 6 * time.Hour
	start := now.Add(-7 * 24 * time.Hour).Truncate(step)
	var pts []historyPoint
	for at := start; at.Before(now); at = at.Add(step) {
		avail := 100.0
		if at.Equal(now.Add(-48 * time.Hour).Truncate(step)) {
			avail = 90 // 两天前那一格 100 个里坏 10 个
		}
		pts = append(pts, historyPoint{at: at, total: 100, avail: avail, rps: 1})
	}
	tableBudget := 42.0

	// 目标窗口 1 天、查看 3 天：坏的那一格之后的 1 天里预算低，过了 1 天回到 100（滚动，不是累计）
	got := rollingBudget(pts, 24*time.Hour, 99, now.Add(-72*time.Hour), now, &tableBudget)
	if len(got) < 10 {
		t.Fatalf("3 天里 6 小时一格：%d 点", len(got))
	}
	first, _ := time.Parse(time.RFC3339, got[0].Timestamp)
	if first.Before(now.Add(-72 * time.Hour)) {
		t.Errorf("从查看窗口的开头起：%v", first)
	}
	low, recovered := false, false
	for _, p := range got[:len(got)-1] {
		at, _ := time.Parse(time.RFC3339, p.Timestamp)
		bad := now.Add(-48 * time.Hour).Truncate(step)
		switch {
		case at.After(bad) && !at.After(bad.Add(24*time.Hour)):
			low = low || p.ErrorBudget < 100
		case at.After(bad.Add(24 * time.Hour)):
			if p.ErrorBudget != 100 {
				t.Errorf("坏的那一格滑出 1 天的窗口后预算回到 100：%v %v", p.Timestamp, p.ErrorBudget)
			}
			recovered = true
		}
	}
	if !low || !recovered {
		t.Errorf("要看得到下降与回升：low=%v recovered=%v %+v", low, recovered, got)
	}
	last := got[len(got)-1]
	if last.ErrorBudget != tableBudget || last.Timestamp != now.Format(time.RFC3339) {
		t.Errorf("最后一点是现在、与表里的数相同：%+v", last)
	}

	// 查看 1 小时（比一格还短）：开头一点 + 现在
	got = rollingBudget(pts, 7*24*time.Hour, 99, now.Add(-time.Hour), now, &tableBudget)
	if len(got) != 2 || got[1].ErrorBudget != tableBudget || got[0].Timestamp != now.Add(-time.Hour).Format(time.RFC3339) {
		t.Errorf("查看窗口比一格短：开头与现在两点：%+v", got)
	}

	// 目标窗口这一轮没采到：没有「现在」那个数，曲线只到最后一格
	got = rollingBudget(pts, 24*time.Hour, 99, now.Add(-24*time.Hour), now, nil)
	if len(got) == 0 || got[len(got)-1].Timestamp == now.Format(time.RFC3339) && got[len(got)-1].ErrorBudget == tableBudget {
		t.Errorf("没有表里的数时不编：%+v", got)
	}
	if got := rollingBudget(nil, 24*time.Hour, 99, now.Add(-24*time.Hour), now, nil); got == nil || len(got) != 0 {
		t.Errorf("什么都没有时是空数组：%v", got)
	}
}
