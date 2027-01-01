package sustained

import (
	"math"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// sampling.go 链路改成只采一部分：好几个服务的请求同一刻少到差不多的比例，而入口自己数的请求没少。真的少了请求，入口也会少；
// 入口后面第一个服务数到的比入口少一大截，只能是链路没采全。说一条「链路数据只剩几成」，不一个个服务报请求少了

const (
	// sampledTogether 至少这么多个服务一起少（服务少的集群：至少两个，并且占一半以上）
	sampledTogether = 3
	// sameShareWithin 各服务剩下的比例，与中间那个差不到这么多倍才算差不多（请求少的服务碰巧就差得多一些，另外按个数放宽）
	sameShareWithin = 1.5
	// entrySteady 入口的请求还有之前的这么多，才算没少；entryFailsMore 入口的错误率比之前高不到这么多（百分点）：
	// 请求在入口就失败了、没到服务的，是真的断了
	entrySteady    = 0.8
	entryFailsMore = 5.0
	// entryAtLeast 入口之前每 5 分钟至少这么多个请求，才说得出少没少
	entryAtLeast = 50
	// entryBefore 出事之前看多久的入口请求；出事前的最后 5 分钟不看（入口的数是最近 5 分钟的）
	entryBefore = 45 * time.Minute
	// sampledFor 连着这么久都是这样才算：断过一阵、刚回来的数据会让所有服务一起跳一下。比单个服务报请求少了要等的（Hold - fewerLate）短
	sampledFor = 4 * time.Minute
)

// entryReading 一个入口最近 5 分钟的请求
type entryReading struct {
	at             time.Time
	n, failPercent float64
}

// sampled 链路只剩几成的这一段
type sampled struct {
	since time.Time
	share float64
	// unsure 没有入口可对：分不清是改了采样，还是真的没人访问了。各服务照常判、照常开事件，只是通知合成一条
	unsure bool
}

// samplingTrack 看链路采了几成用的
type samplingTrack struct {
	entries map[string][]entryReading
	judged  int // 这一份里判得了请求少没少的有几个服务
	sampled *sampled
	// seemsFrom、seemsLately 像是只采了一部分，从什么时候起、最近一次还像
	seemsFrom, seemsLately time.Time
}

// noteEntries 记下各入口自己数的请求
func (c *clusterTrack) noteEntries(r Round) {
	if c.entries == nil {
		c.entries = map[string][]entryReading{}
	}
	for i := range r.OTel.SLOIngress {
		row := &r.OTel.SLOIngress[i]
		key := aiops.IngressEntityKey(row.ServiceKey)
		list := c.entries[key]
		if len(list) > 0 && r.At.Sub(list[len(list)-1].at) < readingEvery {
			continue
		}
		list = append(list, entryReading{r.At, row.RPS * recentSpan.Seconds(), row.ErrorRate})
		for r.At.Sub(list[0].at) > readingKeep {
			list = list[1:]
		}
		c.entries[key] = list
	}
}

// entryUnchanged 这个入口从 from 起请求没少、也没有多失败；之前的请求太少、看不够久时 known 为假
func (c *clusterTrack) entryUnchanged(entry string, from, now time.Time) (unchanged, known bool) {
	list, n, fails, count := c.entries[entry], 0.0, 0.0, 0.0
	if len(list) == 0 || now.Sub(list[len(list)-1].at) > readingGap {
		return false, false
	}
	for _, one := range list {
		if one.at.Before(from.Add(-recentSpan)) && !one.at.Before(from.Add(-entryBefore)) {
			n, fails, count = n+one.n, fails+one.failPercent, count+1
		}
	}
	if count == 0 || n/count < entryAtLeast {
		return false, false
	}
	last := list[len(list)-1]
	return last.n >= entrySteady*n/count && last.failPercent <= fails/count+entryFailsMore, true
}

// nearShare 这个服务剩下的比例与 share 差不多
func (l *loss) nearShare(share float64) bool {
	chance := 2 * math.Sqrt(max(l.left*l.expected, 1)) / l.expected
	return l.left > 0 && l.left <= share*sameShareWithin+chance && l.left >= share/sameShareWithin-chance
}

// watchSampling 看这一刻是不是链路只采了一部分
func (c *clusterTrack) watchSampling(r Round) {
	var fewer []*track
	for _, tr := range c.tracks {
		if tr.loss != nil && !tr.loss.none && r.At.Sub(tr.loss.lately) <= readingGap {
			fewer = append(fewer, tr)
		}
	}
	since, share, together := time.Time{}, 0.0, 0
	for _, first := range fewer { // 以每一个为头，数同一刻少到差不多比例的；取最多的那一批
		var shares []float64
		for _, tr := range fewer {
			if d := tr.loss.from.Sub(first.loss.from); d >= 0 && d <= startedTogether && tr.loss.nearShare(first.loss.left) {
				shares = append(shares, tr.loss.left)
			}
		}
		slices.Sort(shares)
		if n, at := len(shares), first.loss.from; n > together || n == together && n > 0 && (at.Before(since) || at.Equal(since) && shares[n/2] < share) {
			since, share, together = at, shares[n/2], n
		}
	}
	found, contradicted := c.entriesDisagree(r, since, share)
	if together < sampledTogether && (together < 2 || 2*together < c.judged) || contradicted {
		if c.sampled != nil && len(fewer) == 0 {
			c.sampled = nil
		}
		return
	}
	if r.At.Sub(c.seemsLately) > dipFor {
		c.seemsFrom = r.At
	}
	c.seemsLately = r.At
	if c.sampled == nil && !found && c.reportedFewer(fewer, share) < 2 {
		return // 没有入口可对：上游坏了带得下游一起少的不会一个个报，也就没有几条可合
	}
	if c.sampled == nil && r.At.Sub(c.seemsFrom) >= sampledFor {
		c.sampled = &sampled{since: since}
	}
	if c.sampled != nil {
		c.sampled.share, c.sampled.unsure = share, !found && (c.sampled.unsure || c.sampled.share == 0)
	}
}

// reportedFewer 这几个服务里，各自已经报了「请求少了」、剩下的比例又差不多的有几个
func (c *clusterTrack) reportedFewer(fewer []*track, share float64) (n int) {
	for _, tr := range fewer {
		if e := tr.kinds[KindRequests].open(); e != nil && e.told && !e.explained && tr.loss.nearShare(share) {
			n++
		}
	}
	return n
}

// entriesDisagree 入口的请求没少，它后面那个服务数到的却只剩 share：found 至少有一处这样；contradicted 有一处相反
func (c *clusterTrack) entriesDisagree(r Round, since time.Time, share float64) (found, contradicted bool) {
	for _, call := range r.Around.Calls {
		tr := c.byEntity(call.To)
		if tr == nil || !tr.canTell && tr.loss == nil || aiops.ExtractEntityType(call.From) != "ingress" { // 请求太少、说不出少没少的服务不算
			continue
		}
		unchanged, known := c.entryUnchanged(call.From, since, r.At)
		if !known {
			continue
		}
		if fewer := tr.loss != nil && tr.loss.nearShare(share); !unchanged || !fewer {
			return false, true
		}
		found = true
	}
	return found, false
}

// bySampling 这个服务的请求少了，是因为链路只采了一部分
func (c *clusterTrack) bySampling(tr *track) bool {
	return c.sampled != nil && !c.sampled.unsure && tr.loss != nil && !tr.loss.none && !tr.loss.from.Before(c.sampled.since.Add(-startedTogether)) && tr.loss.nearShare(c.sampled.share)
}

// TracesKept 链路数据只剩平时的几成；没有这回事时 ok 为假
func (t *Tracker) TracesKept(clusterID string) (kept aiops.TracesKept, ok bool) {
	if t == nil {
		return kept, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if c := t.clusters[clusterID]; c != nil && c.sampled != nil {
		return aiops.TracesKept{Share: c.sampled.share, Since: c.sampled.since, Unsure: c.sampled.unsure}, true
	}
	return kept, false
}
