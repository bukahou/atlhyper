package slo

import (
	"testing"
	"time"

	slomodel "AtlHyper/model_v3/slo"
)

func TestBarStateOf(t *testing.T) {
	for _, c := range []struct {
		avail, target float64
		want          string
	}{{99.9, 99.5, BarOK}, {99.5, 99.5, BarOK}, {99.2, 99.5, BarWarn}, {98.9, 99.5, BarCrit}, {99.9, 100, BarCrit}} {
		if got := BarStateOf(c.avail, c.target); got != c.want {
			t.Errorf("BarStateOf(%v, %v) = %s", c.avail, c.target, got)
		}
	}
}

func TestDomainBars(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 20, 0, 0, time.UTC)
	h := time.Hour
	history := []slomodel.SLOHistoryPoint{
		// 最后一格（10:00）两个后端：900 个 100% + 100 个 90% → 99%，目标 99.5 → warn（允许 0.5，出错 1）
		{Timestamp: now.Truncate(h), ServiceKey: "a", Availability: 100, TotalRequests: 900},
		{Timestamp: now.Truncate(h), ServiceKey: "b", Availability: 90, TotalRequests: 100},
		// 前一格只有别的入口的服务：none
		{Timestamp: now.Truncate(h).Add(-h), ServiceKey: "other", Availability: 50, TotalRequests: 10},
		// 窗口之外：不算
		{Timestamp: now.Add(-10 * h), ServiceKey: "a", Availability: 0, TotalRequests: 10},
	}
	bars := DomainBars(history, map[string]bool{"a": true, "b": true}, 99.5, now, h, 3)
	if len(bars) != 3 || bars[2].State != BarWarn || bars[1].State != BarNone || bars[0].State != BarNone {
		t.Errorf("状态：%+v", bars)
	}
	if bars[2].From != "2026-12-01T10:00:00Z" || bars[0].From != "2026-12-01T08:00:00Z" {
		t.Errorf("每格的开始时间（UTC）：%s %s", bars[0].From, bars[2].From)
	}
}
