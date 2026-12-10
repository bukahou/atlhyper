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
