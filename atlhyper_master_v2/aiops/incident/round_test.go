package incident

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// segmentsWithGaps 第一段 10 分钟；之后每一段在上一段恢复后隔 gaps[i] 开始、出问题 10 分钟
func segmentsWithGaps(t0 time.Time, gaps ...time.Duration) []Segment {
	end := t0.Add(10 * time.Minute)
	out := []Segment{{StartedAt: t0, EndedAt: &end}}
	for _, g := range gaps {
		start := (*out[len(out)-1].EndedAt).Add(g)
		e := start.Add(10 * time.Minute)
		out = append(out, Segment{StartedAt: start, EndedAt: &e})
	}
	return out
}

// 这一轮的起点：从最后一段往前，与上一段的恢复相隔不到门槛就继续往前
func TestRoundStart(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 7, 3, 0, 0, time.UTC)
	cases := []struct {
		name string
		segs []Segment
		want int
	}{
		{"第 1、2 段隔 4 小时，之后都不到 1 小时 → 第 2 段", segmentsWithGaps(t0, 4*time.Hour, 20*time.Minute, 30*time.Minute, 25*time.Minute, 5*time.Minute, 4*time.Minute, 3*time.Minute), 1},
		{"各段都挨得近 → 第 1 段", segmentsWithGaps(t0, 20*time.Minute, 59*time.Minute), 0},
		{"最后一段隔了 1 小时以上 → 只有它自己", segmentsWithGaps(t0, 10*time.Minute, 2*time.Hour), 2},
		{"恰好满 1 小时 → 不再往前", segmentsWithGaps(t0, time.Hour), 1},
		{"只有一段 → 它自己", segmentsWithGaps(t0), 0},
		{"空 → 0，不崩", nil, 0},
	}
	for _, c := range cases {
		if got := RoundStart(c.segs); got != c.want {
			t.Errorf("%s：得到第 %d 段（下标），要 %d", c.name, got, c.want)
		}
	}

	// 上一段没记下恢复（下一次复发前把它截住）：算挨着，继续往前
	open := []Segment{{StartedAt: t0}, {StartedAt: t0.Add(5 * time.Hour)}}
	if got := RoundStart(open); got != 0 {
		t.Errorf("没记下恢复的上一段算同一轮：%d", got)
	}
}

// 列表与详情带上这一轮的起点与从第几段起；没复发过时就是事件的开始、第 1 段
func TestActivityOf_Round(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 7, 3, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	inc := aiops.Incident{StartedAt: at(0), State: "recovery", Recurrence: 2, DurationS: int64(310 * 60)}
	timeline := []*database.AIOpsIncidentTimeline{
		tl(at(7), aiops.TimelineRecoveryStarted, "状态变更 → recovery (风险 50)"),
		tl(at(248), aiops.TimelineRecurrence, "复发 (风险 50)"), // 隔了 4 小时
		tl(at(257), aiops.TimelineRecoveryStarted, "状态变更 → recovery (风险 50)"),
		tl(at(274), aiops.TimelineRecurrence, "复发 (风险 50)"), // 隔 17 分钟
		tl(at(310), aiops.TimelineRecoveryStarted, "状态变更 → recovery (风险 50)"),
	}
	got := ActivityOf(inc, timeline, at(400))
	if !got.RoundStartedAt.Equal(at(248)) || got.RoundFirstEpisode != 2 || got.Episodes != 3 {
		t.Errorf("这一轮从第 2 段 %v 起：%+v", at(248), got)
	}

	once := ActivityOf(aiops.Incident{StartedAt: t0, State: "stable", DurationS: 60}, nil, at(100))
	if !once.RoundStartedAt.Equal(t0) || once.RoundFirstEpisode != 1 {
		t.Errorf("没复发过：这一轮就是事件本身 %+v", once)
	}
}
