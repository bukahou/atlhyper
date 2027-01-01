package wording

import (
	"testing"
	"time"
)

func TestFormatDuration(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{20 * time.Second, "不到 1 分钟"},
		{5 * time.Minute, "5 分钟"},
		{65 * time.Minute, "1 小时 5 分钟"},
		{2 * time.Hour, "2 小时"},
		{49*time.Hour + 30*time.Minute, "2 天 1 小时"},
		{-time.Minute, "不到 1 分钟"},
	}
	for _, c := range cases {
		if got := Of(Chinese).Duration(c.d); got != c.want {
			t.Errorf("Duration(%v) = %q，期望 %q", c.d, got, c.want)
		}
	}
}
