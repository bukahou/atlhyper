package sustained

import "AtlHyper/model_v3/apm"

// recentTraffic 现在的请求：看 5 分钟还是 15 分钟、每秒几个
type recentTraffic struct {
	few       bool    // 请求少：看 15 分钟的
	n         float64 // 收到的个数
	seconds   float64
	perSecond float64 // 每秒收到几个
	total     float64 // 每秒一共几个：应用只送一部分链路的按比例乘回去
	// exact 每分钟的数加出来的合计；没有时为 nil
	exact *reading
}

func (t *track) traffic() recentTraffic {
	last := t.ring[len(t.ring)-1]
	out := recentTraffic{n: last.n, seconds: apm.SnapshotWindow.Seconds(), few: last.n < minRecent*float64(apm.SnapshotWindow/recentSpan)}
	if line, seconds := t.minutes.lately(last.at); len(line) > 0 && !out.few {
		sum := line.reading(last.at)
		out.exact, out.n, out.seconds = &sum, sum.n, seconds
	} else if !out.few {
		out.n, out.seconds = t.ring.recent(countOf), recentSpan.Seconds()
	}
	out.perSecond = out.n / out.seconds
	out.total = out.perSecond * last.per()
	return out
}

// amount 这一段里的合计（与 traffic 看同样长）
func (t *track) amount(now recentTraffic, value func(reading) float64) float64 {
	switch {
	case now.few:
		return value(t.ring[len(t.ring)-1])
	case now.exact != nil:
		return value(*now.exact)
	}
	return min(t.ring.recent(value), now.n)
}
