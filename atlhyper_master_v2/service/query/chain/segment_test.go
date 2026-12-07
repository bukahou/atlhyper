package chain

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// 复发过的事件：故障链的时间轴、各环起点与变更按这一段（最后一段）算，不按最早那次
func TestCurrentSegment_ChainFollowsLastSegment(t *testing.T) {
	seg := t0.Add(4 * time.Hour)
	d := detailOf("shop/service/checkout", member("shop", "service", "checkout"), member("shop", "pod", "old-pod"))
	d.State, d.ResolvedAt, d.Recurrence = aiops.StateRecovery, nil, 1
	d.DurationS = int64(seg.Add(20*time.Minute).Sub(t0) / time.Second) // 最后一次进入恢复观察在这一段开始后 20 分钟
	d.IncidentEpisodes = aiops.IncidentEpisodes{LastActiveAt: seg, Episodes: 2}
	signals := []aiops.MemberSignal{
		{EntityKey: "shop/service/checkout", FirstSeen: t0, LastSeen: seg.Add(5 * time.Minute)},
		{EntityKey: "shop/pod/old-pod", FirstSeen: t0, LastSeen: t0.Add(5 * time.Minute)}, // 只在第 1 段
	}
	sd, ss := CurrentSegment(d, signals)
	if !sd.StartedAt.Equal(seg) || sd.DurationS != 20*60 {
		t.Errorf("这一段：%v %d", sd.StartedAt, sd.DurationS)
	}
	if !d.StartedAt.Equal(t0) {
		t.Error("不改原来的详情")
	}
	if len(ss) != 1 || ss[0].EntityKey != "shop/service/checkout" || !ss[0].FirstSeen.Equal(seg) {
		t.Errorf("只留跨进这一段的信号、起点不早于这一段：%+v", ss)
	}
	c := Build(context.Background(), sd, ss, snapWithSeries(), nil, seg.Add(time.Hour))
	if c.Window.From != utc(seg.Add(-lead)) || c.Window.To != utc(seg.Add(20*time.Minute+trail)) {
		t.Errorf("时间轴：%s → %s", c.Window.From, c.Window.To)
	}

	once := detailOf("shop/service/checkout", member("shop", "service", "checkout"))
	once.IncidentEpisodes = aiops.IncidentEpisodes{LastActiveAt: t0, Episodes: 1}
	if got, gotSignals := CurrentSegment(once, signals); got != once || len(gotSignals) != 2 {
		t.Error("没复发过：原样")
	}
}
