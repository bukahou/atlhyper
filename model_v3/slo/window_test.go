package slo

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestCheckWindow(t *testing.T) {
	for _, w := range Windows {
		if err := CheckWindow(w); err != nil {
			t.Errorf("%q 应是合法窗口: %v", w, err)
		}
	}
	for _, bad := range []string{"1d", "30d", "15min", "", "7D"} {
		if err := CheckWindow(bad); !errors.Is(err, ErrUnknownWindow) {
			t.Errorf("%q 应返回 ErrUnknownWindow，实际 %v", bad, err)
		}
	}
	if CheckWindow(DefaultWindow) != nil {
		t.Error("默认窗口必须是合法窗口")
	}
}

// 目标窗口按天数对上正好一样长的一档；对不上的不顶替
func TestTargetWindow(t *testing.T) {
	for days, want := range map[int]string{1: "24h", 3: "3d", 7: "7d", 30: "30d", 90: "90d"} {
		if got, ok := TargetWindow(days); !ok || got != want {
			t.Errorf("%d 天 → %q %v，want %q", days, got, ok, want)
		}
	}
	for _, days := range []int{0, -1, 2, 60} {
		if got, ok := TargetWindow(days); ok {
			t.Errorf("%d 天没有对应的一档，却给了 %q", days, got)
		}
	}
}

// 每一档的格宽（Agent 采集与 Master 画按时间的分布用同一份）；不认识的窗口为 0
func TestWindowBucket(t *testing.T) {
	want := map[string]time.Duration{"1h": 5 * time.Minute, "6h": 30 * time.Minute, "24h": time.Hour, "3d": 3 * time.Hour, "7d": 6 * time.Hour}
	for _, w := range Windows {
		if got := WindowBucket(w); got != want[w] {
			t.Errorf("%s 的格宽 %v，want %v", w, got, want[w])
		}
		if WindowDuration(w)%WindowBucket(w) != 0 {
			t.Errorf("%s 不是整数格", w)
		}
	}
	if got := WindowBucket("2d"); got != 0 {
		t.Errorf("不认识的窗口给了格宽 %v", got)
	}
}

// 长窗口另列：Station 每轮预先算的几档不变，页面与 AI 能看的多两档
func TestLongWindows(t *testing.T) {
	if want := []string{"1h", "6h", "24h", "3d", "7d"}; !slices.Equal(Windows, want) {
		t.Errorf("Station 每轮算的几档变了：%v，应为 %v", Windows, want)
	}
	if want := []string{"1h", "6h", "24h", "3d", "7d", "30d", "90d"}; !slices.Equal(ViewWindows(), want) {
		t.Errorf("能看的几档：%v，应为 %v", ViewWindows(), want)
	}
	for _, w := range LongWindows {
		if CheckViewWindow(w) != nil || !IsLongWindow(w) {
			t.Errorf("%s 应能看、算长窗口", w)
		}
		if got := WindowBucket(w); got != 24*time.Hour {
			t.Errorf("%s 一格 %v，应为一天", w, got)
		}
	}
	for _, w := range Windows {
		if CheckViewWindow(w) != nil || IsLongWindow(w) {
			t.Errorf("%s 应能看、不算长窗口", w)
		}
	}
	if err := CheckViewWindow("60d"); !errors.Is(err, ErrUnknownWindow) {
		t.Errorf("60d 应返回 ErrUnknownWindow，实际 %v", err)
	}
}
