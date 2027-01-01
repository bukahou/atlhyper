package chain

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// recurredDetail 三段的事件：第 1 段在 t0，第 2 段 4 小时后（另一次故障），第 3 段在第 2 段恢复后 20 分钟（同一轮）
func recurredDetail() (*aiops.IncidentDetail, time.Time, time.Time) {
	round := t0.Add(4 * time.Hour)
	last := round.Add(30 * time.Minute)
	d := detailOf("shop/service/checkout", member("shop", "service", "checkout"), member("shop", "pod", "old-pod"))
	d.State, d.ResolvedAt, d.Recurrence = aiops.StateRecovery, nil, 2
	d.DurationS = int64(last.Add(20*time.Minute).Sub(t0) / time.Second) // 最后一次进入恢复观察在最后一段开始后 20 分钟
	end1, end2, end3 := t0.Add(10*time.Minute), round.Add(10*time.Minute), last.Add(20*time.Minute)
	d.Segments = []aiops.IncidentSegment{{StartedAt: t0, EndedAt: &end1}, {StartedAt: round, EndedAt: &end2}, {StartedAt: last, EndedAt: &end3}}
	d.IncidentEpisodes = aiops.IncidentEpisodes{LastActiveAt: last, Episodes: 3, RoundStartedAt: round, RoundFirstEpisode: 2}
	return d, round, last
}

// 复发过的事件：故障链的时间轴、各环起点与变更按这一轮（挨得近的几段）的起点算，不按最早那次、也不只看最后一段
func TestCurrentRound_ChainFollowsRound(t *testing.T) {
	d, round, last := recurredDetail()
	signals := []aiops.MemberSignal{
		{EntityKey: "shop/service/checkout", FirstSeen: t0, LastSeen: last.Add(5 * time.Minute)},
		{EntityKey: "shop/pod/old-pod", FirstSeen: t0, LastSeen: t0.Add(5 * time.Minute)}, // 只在第 1 段
	}
	sd, ss := CurrentRound(d, signals)
	if !sd.StartedAt.Equal(round) || sd.DurationS != int64(last.Add(20*time.Minute).Sub(round)/time.Second) {
		t.Errorf("这一轮：%v %d", sd.StartedAt, sd.DurationS)
	}
	if !d.StartedAt.Equal(t0) {
		t.Error("不改原来的详情")
	}
	if len(ss) != 1 || ss[0].EntityKey != "shop/service/checkout" || !ss[0].FirstSeen.Equal(round) {
		t.Errorf("只留跨进这一轮的信号、起点不早于这一轮：%+v", ss)
	}
	c := Build(context.Background(), sd, ss, snapWithSeries(), nil, last.Add(time.Hour))
	if c.Window.From != utc(round.Add(-lead)) || c.Window.To != utc(last.Add(20*time.Minute+trail)) {
		t.Errorf("时间轴：%s → %s", c.Window.From, c.Window.To)
	}
	// 时间轴跨了几段：各段的起止随链给出，页面写在图下
	if c.Round == nil || c.Round.FirstEpisode != 2 || c.Round.LastEpisode != 3 || len(c.Round.Segments) != 2 ||
		c.Round.Segments[0].Episode != 2 || c.Round.Segments[0].StartedAt != utc(round) || c.Round.Segments[1].EndedAt == nil || *c.Round.Segments[1].EndedAt != utc(last.Add(20*time.Minute)) {
		t.Errorf("这一轮的各段：%+v", c.Round)
	}

	once := detailOf("shop/service/checkout", member("shop", "service", "checkout"))
	once.IncidentEpisodes = aiops.IncidentEpisodes{LastActiveAt: t0, Episodes: 1, RoundStartedAt: t0, RoundFirstEpisode: 1}
	if got, gotSignals := CurrentRound(once, signals); got != once || len(gotSignals) != 2 {
		t.Error("没复发过：原样")
	}
	if c := Build(context.Background(), once, nil, nil, nil, t0.Add(time.Hour)); c.Round != nil {
		t.Errorf("没复发过：不给这一轮 %+v", c.Round)
	}

	// 各段都挨得近：这一轮就是整起事件，时间轴从最早那次起，各段照样给
	whole, _, _ := recurredDetail()
	whole.RoundStartedAt, whole.RoundFirstEpisode = t0, 1
	if got, _ := CurrentRound(whole, signals); !got.StartedAt.Equal(t0) {
		t.Errorf("这一轮从第 1 段起：%v", got.StartedAt)
	}
	if c := Build(context.Background(), whole, nil, nil, nil, t0.Add(10*time.Hour)); c.Round == nil || c.Round.FirstEpisode != 1 || len(c.Round.Segments) != 3 {
		t.Errorf("整起事件是一轮：%+v", c.Round)
	}
}
