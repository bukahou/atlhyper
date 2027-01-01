package core

import (
	"sync"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// blinking.go 断一分钟、好一分钟来回好几次的工作负载：每次都在「连着两分钟」之前就好了，单看哪一次都不够开事件，
// 可是有一半时间全断着。最近十分钟里断够了次数与时间，中间好的那一小段也接着用断着时的风险

const (
	blinkWindow = 10 * time.Minute
	blinkTimes  = 3               // 至少断过几次：一次发布、一次重启不算
	blinkTotal  = 3 * time.Minute // 加起来断了多久
	blinkGap    = 3 * time.Minute // 上一次断完之后好了这么久，就当它好了
	// blinkStep 两份快照隔得比它久，中间断没断着不知道，不算进断的时间
	blinkStep = 30 * time.Second
)

// blinkingWorkloads 各集群的工作负载最近几次全断（一个能接请求的副本都没有）
type blinkingWorkloads struct {
	mu       sync.Mutex
	clusters map[string]map[string]*blinkTrack // 集群 → 主体键
}

type blinkTrack struct {
	outages []blinkOutage
	down    bool               // 上一轮断着
	seen    time.Time          // 上一轮
	risk    *aiops.SubjectRisk // 最近一次断着时的风险
}

type blinkOutage struct{ from, to time.Time }

// hold 看这一轮各工作负载断没断，忽好忽坏的把断着时的风险放回去。副本数看 Serving（这一轮没采到的没有它，不看）
func (b *blinkingWorkloads) hold(clusterID string, subjectRisks map[string]*aiops.SubjectRisk, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.clusters == nil {
		b.clusters = map[string]map[string]*blinkTrack{}
	}
	tracks := b.clusters[clusterID]
	if tracks == nil {
		tracks = map[string]*blinkTrack{}
		b.clusters[clusterID] = tracks
	}
	for key, sr := range subjectRisks {
		if sr == nil || sr.Serving == nil {
			continue
		}
		down := sr.Serving.Desired > 0 && sr.Serving.Available <= 0
		t := tracks[key]
		if t == nil {
			if !down {
				continue
			}
			t = &blinkTrack{}
			tracks[key] = t
		}
		t.observe(down, now)
		switch {
		case down:
			t.risk = sr
		case t.blinking(now) && sr.RFinal < t.risk.RFinal && len(sr.EvidenceGaps()) == 0:
			held := *t.risk
			held.Serving, held.Evidence = sr.Serving, &aiops.SubjectEvidence{FreshRFinal: t.risk.BasisRFinal()}
			subjectRisks[key] = &held
		}
		if sr := subjectRisks[key]; t.blinking(now) && sr.Confirmed == nil && sr.RFinal > 0 {
			// 断够了次数就是确认过了：当场开，从第一次断算起。比跟着坏的上游开始得晚的话，上游归不到它下面；升级照旧再看五分钟
			sr.Confirmed = &aiops.ConfirmedRisk{RFinal: min(sr.RFinal, sustainedOpensAt), Since: t.outages[0].from}
		}
	}
	for key, t := range tracks {
		if len(t.outages) == 0 || now.Sub(t.outages[len(t.outages)-1].to) > blinkWindow {
			delete(tracks, key)
		}
	}
}

func (t *blinkTrack) observe(down bool, now time.Time) {
	joined := t.down && now.Sub(t.seen) <= blinkStep
	if joined { // 上一轮到这一轮之间断着
		t.outages[len(t.outages)-1].to = now
	}
	if down && !joined {
		t.outages = append(t.outages, blinkOutage{from: now, to: now})
	}
	for len(t.outages) > 0 && now.Sub(t.outages[0].to) > blinkWindow {
		t.outages = t.outages[1:]
	}
	t.down, t.seen = down, now
}

// blinking 最近十分钟里断够了次数与时间，上一次断完还没好多久
func (t *blinkTrack) blinking(now time.Time) bool {
	if len(t.outages) < blinkTimes || now.Sub(t.outages[len(t.outages)-1].to) > blinkGap {
		return false
	}
	var total time.Duration
	for _, o := range t.outages {
		total += o.to.Sub(o.from)
	}
	return total >= blinkTotal
}
