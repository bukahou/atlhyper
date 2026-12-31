package slo

import (
	"testing"
	"time"
)

// 顶栏的时间范围 → 用哪一档预先算好的窗口、怎么换的（页面据此写明「显示的是…」）
func TestWindowFor(t *testing.T) {
	for _, c := range []struct {
		span         time.Duration
		endsNow      bool
		window, note string
	}{
		{time.Hour, true, "1h", WindowExact},
		{24 * time.Hour, true, "24h", WindowExact},
		{7 * 24 * time.Hour, true, "7d", WindowExact},
		{15 * time.Minute, true, "1h", WindowRounded},
		{2 * time.Hour, true, "6h", WindowRounded},
		{30 * 24 * time.Hour, true, "7d", WindowLongest},
		{3 * time.Hour, false, DefaultWindow, WindowCustom},
	} {
		w, note := WindowFor(c.span, c.endsNow)
		if w != c.window || note != c.note {
			t.Errorf("%v（到现在 %v）→ %q %q，want %q %q", c.span, c.endsNow, w, note, c.window, c.note)
		}
	}
}

// 页面能看到更早：7 天以内与原来一样，更长的用 30 天、90 天，比 90 天还长的用 90 天并说明
func TestViewWindowFor(t *testing.T) {
	const day = 24 * time.Hour
	for _, c := range []struct {
		span, ago    time.Duration
		window, note string
	}{
		{15 * time.Minute, 0, "1h", WindowRounded},
		{24 * time.Hour, 0, "24h", WindowExact},
		{7 * day, 0, "7d", WindowExact},
		{8 * day, 0, "30d", WindowRounded},
		{30 * day, 0, "30d", WindowExact},
		{31 * day, 0, "90d", WindowRounded},
		{90 * day, 0, "90d", WindowExact},
		{91 * day, 0, "90d", WindowLongest},
		{365 * day, 0, "90d", WindowLongest},
		// 自己选的一段：终点是选的那一刻，之后一直停在那里。更长的一天才一格，一天以内都算到现在
		{30 * day, 5 * time.Hour, "30d", WindowExact},
		{30 * day, 24 * time.Hour, "30d", WindowExact},
		{30 * day, 25 * time.Hour, DefaultWindow, WindowCustom},
		{7 * day, time.Minute, "7d", WindowExact},
		{7 * day, 2 * time.Minute, DefaultWindow, WindowCustom},
		{time.Hour, 5 * time.Minute, DefaultWindow, WindowCustom},
		// 跨过夏令时的 30 天差一小时，还是 30 天
		{30*day + time.Hour, 0, "30d", WindowExact},
		{30*day - time.Hour, 0, "30d", WindowExact},
		{30*day + 2*time.Hour, 0, "90d", WindowRounded},
		{7*day + time.Hour, 0, "30d", WindowRounded},
	} {
		if w, note := ViewWindowFor(c.span, c.ago); w != c.window || note != c.note {
			t.Errorf("%v（%v 前结束）→ %q %q，want %q %q", c.span, c.ago, w, note, c.window, c.note)
		}
	}
}
