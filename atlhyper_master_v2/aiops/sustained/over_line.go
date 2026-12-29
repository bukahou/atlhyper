package sustained

import (
	"math"
	"time"
)

// over_line.go 错误率过了固定的线、却不到「持续变差」要的倍数的：同样是和平时比差了、一直没回来，满一天也能认作新的平时

// overLately 这么久以内还是过线的才算现在还在
const overLately = 10 * time.Minute

// overErrors 这个服务的错误率过了固定的线、过得不像平时的那一段，写成与「持续变差」同样的几个数；没有时 ok 为假
func (c *clusterTrack) overErrors(tr *track, now time.Time) (f Finding, ok bool) {
	over := c.over[failingKey(tr.entity)]
	if over == nil || over.lately.IsZero() || now.Sub(over.lately) > overLately || len(tr.ring) == 0 {
		return Finding{}, false
	}
	of := kindOfService{key: tr.key, kind: KindErrors}
	v := tr.judgeErrors(c.hours.usualAt(tr.key, now, over.since, c.bad[of]...), tr.traffic(), nil)
	if !v.ok {
		return Finding{}, false
	}
	return tr.finding(KindErrors, &episode{since: over.since, last: v}), true
}

// acceptOver 认下 overErrors 给出的那一段：之后与「持续变差」认下的一样看着
func (c *clusterTrack) acceptOver(tr *track, level *acceptedLevel, now time.Time) {
	since := now
	if over := c.over[failingKey(tr.entity)]; over != nil {
		since = over.since
	}
	(&episode{since: since, lastWorse: now, judged: now, confirmed: true, told: true, accepted: level}).put(&tr.kinds[KindErrors])
}

const (
	// probesPerDay 外部探测半分钟打一次
	probesPerDay = 24 * 60 * 2
	// chanceEvery 碰巧连着失败这么多次，平均三十天才遇上一回的，才不算碰巧
	chanceEvery = 30.0
)

// ProbeFailuresByChance 从外面打 entity 这个服务，按人认下的错误率，碰巧连着失败几次还不算稀奇；没认过为 0
func (t *Tracker) ProbeFailuresByChance(clusterID, entity string) int {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.clusters[clusterID]
	if c == nil {
		return 0
	}
	rate := 0.0
	for _, tr := range c.tracks {
		if level := tr.kinds[KindErrors].top(); tr.entity == entity && level != nil {
			rate = max(rate, level.value/100)
		}
	}
	switch {
	case rate <= 0:
		return 0
	case rate >= 1:
		return math.MaxInt
	}
	return int(math.Log(1/(probesPerDay*chanceEvery)) / math.Log(rate))
}
