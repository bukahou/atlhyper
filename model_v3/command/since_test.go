package command

import (
	"testing"
	"time"
)

func TestParseSince(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"15m": 15 * time.Minute, "1h": time.Hour, "24h": 24 * time.Hour, "720h": 720 * time.Hour,
		"7d": 7 * 24 * time.Hour, "1d": 24 * time.Hour, "30d": 30 * 24 * time.Hour,
	} {
		got, err := ParseSince(in)
		if err != nil || got != want {
			t.Errorf("%q → %v %v，要 %v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "0d", "-1d", "d", "1.5d", "7dd", "abc", "0", "-5m", "99999999999d"} {
		if _, err := ParseSince(in); err == nil {
			t.Errorf("%q 应报错", in)
		}
	}
	if err := (TimeWindow{Since: "7d"}).validate(); err != nil {
		t.Errorf("TimeWindow 应认 7d：%v", err)
	}
	if got := (TimeWindow{Since: "7d"}).SinceOr(time.Minute); got != 7*24*time.Hour {
		t.Errorf("SinceOr(7d) = %v", got)
	}
}
