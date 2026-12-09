package cluster

import (
	"testing"
	"time"
)

// 上一次结束的原因只有结束时刻落在问的那段时间里才算；没有原因、没有时刻、时刻写错的都不算
func TestLastTerminationWithin(t *testing.T) {
	now := time.Date(2026, 12, 8, 5, 57, 53, 0, time.UTC)
	from, to := now.Add(-10*time.Minute), now
	at := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	cases := []struct {
		name string
		c    PodContainerDetail
		want bool
	}{
		{"在这段里", PodContainerDetail{LastTerminationReason: "OOMKilled", LastTerminationTime: at(-2 * time.Minute)}, true},
		{"正好在起点", PodContainerDetail{LastTerminationReason: "OOMKilled", LastTerminationTime: at(-10 * time.Minute)}, true},
		{"早于这段（几小时前的旧原因）", PodContainerDetail{LastTerminationReason: "OOMKilled", LastTerminationTime: at(-3*time.Hour - 34*time.Minute)}, false},
		{"晚于这段", PodContainerDetail{LastTerminationReason: "Error", LastTerminationTime: at(time.Minute)}, false},
		{"没有时刻", PodContainerDetail{LastTerminationReason: "OOMKilled"}, false},
		{"时刻写错", PodContainerDetail{LastTerminationReason: "OOMKilled", LastTerminationTime: "yesterday"}, false},
		{"没有原因", PodContainerDetail{LastTerminationTime: at(-time.Minute)}, false},
	}
	for _, c := range cases {
		if got := c.c.LastTerminationWithin(from, to); got != c.want {
			t.Errorf("%s：%v，want %v", c.name, got, c.want)
		}
	}
	if got, ok := (&PodContainerDetail{LastTerminationTime: at(-time.Hour)}).LastTerminatedAt(); !ok || !got.Equal(now.Add(-time.Hour)) {
		t.Errorf("LastTerminatedAt = %v %v", got, ok)
	}
}
