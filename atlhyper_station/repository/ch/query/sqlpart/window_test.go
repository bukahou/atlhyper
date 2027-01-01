package sqlpart

import (
	"testing"
	"time"
)

// 相对时间有上限（执行方自己守门，不只靠 Master）
func TestSinceSeconds_Capped(t *testing.T) {
	if got := SinceSeconds(365 * 24 * time.Hour); got != int64(maxQueryWindow.Seconds()) {
		t.Errorf("一年 → %d 秒，want 上限 %d", got, int64(maxQueryWindow.Seconds()))
	}
	if got := SinceSeconds(0); got != 300 {
		t.Errorf("没给 → %d，want 默认 300", got)
	}
}

func TestSinceSeconds(t *testing.T) {
	if SinceSeconds(5*time.Minute) != 300 {
		t.Error("5m should be 300s")
	}
	if SinceSeconds(0) != 300 {
		t.Error("0 should default to 300s")
	}
	if SinceSeconds(-1*time.Minute) != 300 {
		t.Error("negative should default to 300s")
	}
}
