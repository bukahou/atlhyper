package sustained

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// failing_share.go 给人看的「现在几成的请求失败」：判断看的是最近几分钟的合计，刚坏的头几分钟里它还装着没坏的那一段，
// 照它写会把六成说成三成。所以那一段从坏的那一刻起算；判断本身照旧看原来的合计

// FailingShare 这个服务从坏的那一刻到现在失败了几成（0–1）。没在坏着、看得到的那一段早就全是坏的（照原来的数就对）、
// 坏了以后来的请求还太少（不到 aiops.MinServiceRequests 个，说不出几成）、旧版 Agent 不带每分钟的数时 ok 为假
func (t *Tracker) FailingShare(clusterID, serviceKey string, now time.Time) (share float64, ok bool) {
	if t == nil {
		return 0, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.clusters[clusterID]
	if c == nil || c.tracks[serviceKey] == nil {
		return 0, false
	}
	tr := c.tracks[serviceKey]
	w := tr.watches[metricWatch(aiops.MetricAPMErrorRate)]
	if w == nil {
		return 0, false
	}
	return tr.failingShare(w.look, now)
}

func (t *track) failingShare(look Look, now time.Time) (share float64, ok bool) {
	if !look.Going || len(t.ring) == 0 || len(t.minutes) == 0 {
		return 0, false
	}
	window := time.Duration(t.traffic().seconds * float64(time.Second))
	if !look.From.After(now.Add(-window)) {
		return 0, false
	}
	// 坏的那一刻多半在一分钟的中间：后面几分钟的请求够多时，不要这半好半坏的一分钟
	for _, from := range []time.Time{look.From.Add(time.Minute), look.From} {
		if sum := t.minutes.since(from).reading(now); sum.n >= aiops.MinServiceRequests {
			return sum.errs / sum.n, true
		}
	}
	return 0, false
}
