package model

import (
	"testing"
	"time"
)

func TestDataWindow(t *testing.T) {
	to := time.Date(2026, 1, 2, 3, 4, 5, 600, time.UTC)
	if w := WindowLast(60, to); w.Minutes != 60 || w.From.Format(time.RFC3339) != "2026-01-02T02:04:05Z" || w.To.Format(time.RFC3339Nano) != "2026-01-02T03:04:05Z" {
		t.Errorf("最近 1 小时：%+v", w)
	}
	if w := WindowAt(to); w.Minutes != 0 || !w.From.Equal(w.To) {
		t.Errorf("一个时刻的读数：%+v", w)
	}
}
