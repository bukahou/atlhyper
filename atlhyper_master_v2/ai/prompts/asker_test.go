package prompts

import (
	"strings"
	"testing"
	"time"
)

// 第 3 题里把「现在」写成了别的时刻、时区写成了别的名字：提问时的现在时刻与时区由系统给出（按提问人的时区写好），模型不用猜
func TestAskerLineHasCurrentTime(t *testing.T) {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skip("没有时区数据")
	}
	now := time.Date(2026, 12, 5, 13, 36, 0, 0, time.UTC)
	line := AskerTimeZone(tokyo, now)
	for _, want := range []string{"2026-12-05 22:36", "Asia/Tokyo", "UTC+09:00"} {
		if !strings.Contains(line, want) {
			t.Errorf("提问人那一行要有 %q：%q", want, line)
		}
	}
}
