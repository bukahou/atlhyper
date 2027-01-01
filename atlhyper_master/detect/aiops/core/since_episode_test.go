package core

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 「已经多久」与事件这一段的开始是同一个数；一起事件里后来又变差的另一种照自己的
func TestSinceEpisode(t *testing.T) {
	start := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name        string
		since, want time.Duration
	}{
		{"差两分钟的是同一段", 2 * time.Minute, 0},
		{"中间恢复过、比这一段还早的", -40 * time.Minute, 0},
		{"半小时后又变差的另一种", 30 * time.Minute, 30 * time.Minute},
	} {
		own := &aiops.IncidentProblem{Usual: &aiops.WorseThanUsual{Since: start.Add(c.since)}}
		tr := aiops.IncidentTransition{EpisodeStartedAt: start, Problem: own}
		sinceEpisode(&tr)
		if got := tr.Problem.Usual.Since.Sub(start); got != c.want {
			t.Errorf("%s：从 %v 算，应为 %v", c.name, got, c.want)
		}
		if own.Usual.Since != start.Add(c.since) {
			t.Errorf("%s：改了原来那一份", c.name)
		}
	}
}
