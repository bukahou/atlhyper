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
		{30 * 24 * time.Hour, true, "7d", WindowRounded},
		{3 * time.Hour, false, DefaultWindow, WindowCustom},
	} {
		w, note := WindowFor(c.span, c.endsNow)
		if w != c.window || note != c.note {
			t.Errorf("%v（到现在 %v）→ %q %q，want %q %q", c.span, c.endsNow, w, note, c.window, c.note)
		}
	}
}

// 页面能看到更早：7 天以内与原来一样，更长的用 30 天、90 天
func TestViewWindowFor(t *testing.T) {
	const day = 24 * time.Hour
	for _, c := range []struct {
		span         time.Duration
		endsNow      bool
		window, note string
	}{
		{15 * time.Minute, true, "1h", WindowRounded},
		{24 * time.Hour, true, "24h", WindowExact},
		{7 * day, true, "7d", WindowExact},
		{8 * day, true, "30d", WindowRounded},
		{30 * day, true, "30d", WindowExact},
		{31 * day, true, "90d", WindowRounded},
		{90 * day, true, "90d", WindowExact},
		{365 * day, true, "90d", WindowRounded},
		{30 * day, false, DefaultWindow, WindowCustom},
	} {
		if w, note := ViewWindowFor(c.span, c.endsNow); w != c.window || note != c.note {
			t.Errorf("%v（到现在 %v）→ %q %q，want %q %q", c.span, c.endsNow, w, note, c.window, c.note)
		}
	}
}
