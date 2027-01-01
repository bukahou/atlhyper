package sustained

import (
	"cmp"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// accepting.go 认下、撤回，与主控重启之后放回来

// mostOperations 一次最多认几个接口（拖累最多的几个）：一起里能认的一共 16 项
const mostOperations = 8

// Current 一个实体现在在变差的几种，含看出来是被调用的服务带的、错误率过了固定的线的
func (t *Tracker) Current(clusterID, entity string, now time.Time) []Finding {
	if t == nil || t.reader == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.clusters[clusterID]
	if c == nil {
		return nil
	}
	var out []Finding
	for _, tr := range c.tracks {
		if tr.entity != entity {
			continue
		}
		for kind, e := range tr.kinds {
			if e = e.open(); e != nil && e.confirmed && !e.quiet && e.last.usual.Now != nil {
				out = append(out, tr.finding(Kind(kind), e))
			}
		}
		if e := tr.kinds[KindLatency].open(); e == nil || !e.confirmed || e.quiet { // 整个服务没变慢：慢的几个接口各是一项
			var slow []*episode
			for _, op := range tr.slowOperations() {
				if e := op.episode.open(); e != nil && e.confirmed && !e.quiet && e.last.usual.Now != nil {
					slow = append(slow, e)
				}
			}
			slices.SortStableFunc(slow, func(a, b *episode) int { return cmp.Compare(b.last.extra, a.last.extra) })
			for _, e := range slow[:min(len(slow), mostOperations)] {
				out = append(out, tr.finding(KindLatency, e))
			}
		}
		if e := tr.kinds[KindErrors]; e == nil || !e.confirmed && e.accepted == nil {
			if f, ok := c.overErrors(tr, now); ok {
				out = append(out, f)
			}
		}
	}
	slices.SortFunc(out, compareFindings)
	return out
}

// Accept 把几项认作新的平时：从这时起不再报，除非比它还差很多
func (t *Tracker) Accept(rows []aiops.NewUsual) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range rows {
		row := &rows[i]
		c := t.cluster(row.ClusterID)
		kind, ok := kindOf(row.Metric)
		tr := c.tracks[row.ServiceKey]
		if !ok || tr == nil {
			continue
		}
		if name := row.Numbers.Alone(); name != "" {
			if op := tr.slow[name]; op != nil && op.episode.open() != nil {
				op.episode.open().accepted = levelOf(row)
			}
		} else if e := tr.kinds[kind].open(); e != nil && e.confirmed {
			e.accepted = levelOf(row)
			if kind == KindLatency {
				tr.forgetOperations()
			}
		} else if kind == KindErrors {
			c.acceptOver(tr, levelOf(row), row.AcceptedAt)
		}
		switch kind { // 过了固定的线的，从现在起也按认下的水平看
		case KindErrors:
			delete(c.over, failingKey(row.EntityKey))
		case KindLatency:
			delete(c.over, row.EntityKey)
		}
	}
}

// forgetOperations 整个服务的快慢被认下了：各接口在变慢的几段放下，从现在起按最近这几天的样子重新看 —— 那里头已经有认下的水平了
func (t *track) forgetOperations() {
	for _, op := range t.slow {
		slot := &op.episode
		for *slot != nil && (*slot).accepted != nil {
			slot = &(*slot).beyond
		}
		*slot = nil
	}
}

func levelOf(row *aiops.NewUsual) *acceptedLevel {
	level := &acceptedLevel{id: row.ID, at: row.AcceptedAt, p99: row.P99Ms}
	if row.Numbers.Now != nil {
		level.value = *row.Numbers.Now
	}
	return level
}

// Undo 撤回认下的几项：照原来的平时接着判，还差着的下一轮就报
func (t *Tracker) Undo(clusterID string, ids []int64) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, tr := range t.cluster(clusterID).tracks {
		tr.each(func(e *episode) {
			if e.accepted != nil && slices.Contains(ids, e.accepted.id) {
				e.accepted, e.beyond = nil, nil
			}
		})
	}
}

// BuiltOn 这几项上面又认过一层（比它们还差的后来也被认下）：先撤那一层
func (t *Tracker) BuiltOn(clusterID string, ids []int64) (built bool) {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, tr := range t.cluster(clusterID).tracks {
		tr.each(func(e *episode) {
			built = built || e.accepted != nil && slices.Contains(ids, e.accepted.id) && e.beyond.top() != nil
		})
	}
	return built
}

// LoadAccepted 主控启动时放回认下的几项；自己回到原来、已经不算数的，记着差着的是哪一段
func (t *Tracker) LoadAccepted(rows []aiops.NewUsual) {
	if t == nil || t.reader == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, row := range rows {
		kind, ok := kindOf(row.Metric)
		if !ok {
			continue
		}
		switch c := t.cluster(row.ClusterID); row.EndReason {
		case "":
			c.accepted = append(c.accepted, row)
		case aiops.NewUsualReturned:
			at := kindOfService{row.ServiceKey, kind, row.Numbers.Alone()}
			c.bad[at] = append(c.bad[at], span{row.Numbers.Since, row.EndedAt})
		}
	}
}

// TakeEnded 取走自己不算数了的几项（取走就不再给）
func (t *Tracker) TakeEnded(clusterID string) []Ended {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.clusters[clusterID]
	if c == nil {
		return nil
	}
	out := c.ended
	c.ended = nil
	return out
}

// adoptAccepted 主控重启前认下的，接回它的服务上
func (c *clusterTrack) adoptAccepted() {
	for i := range c.accepted {
		row := &c.accepted[i]
		kind, _ := kindOf(row.Metric)
		tr := c.tracks[row.ServiceKey]
		if tr == nil {
			tr = c.track(row.ServiceKey, row.EntityKey)
		}
		e := &episode{since: row.Numbers.Since, lastWorse: row.Numbers.Since, confirmed: true, held: true, told: true, accepted: levelOf(row)}
		if row.Numbers.Alone() != "" {
			tr.resumeOperation(row.Numbers.Operation, e)
		} else {
			e.put(&tr.kinds[kind])
		}
	}
	c.accepted = nil
}
