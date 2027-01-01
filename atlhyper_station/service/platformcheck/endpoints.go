package platformcheck

import (
	"math"
	"time"

	"AtlHyper/common/timeptr"
	"AtlHyper/model/cluster"
)

// endpointBook 每个 API server、每个 DNS 地址：连着几轮不正常、最近一次答得对
type endpointBook struct {
	states map[string]*endpointState
}

type endpointState struct {
	streak int
	since  time.Time
	lastOK time.Time
}

func newEndpointBook() *endpointBook { return &endpointBook{states: map[string]*endpointState{}} }

// observe 按这一轮的结果更新，返回各条的情况；这一轮没来得及查的不列
func (b *endpointBook) observe(targets []endpointTarget, got attempts, at time.Time) []cluster.EndpointCheck {
	out := make([]cluster.EndpointCheck, 0, len(targets))
	for _, t := range targets {
		a, done := got[t.key()]
		if !done {
			continue
		}
		st := b.states[t.key()]
		if st == nil {
			st = &endpointState{}
			b.states[t.key()] = st
		}
		c := cluster.EndpointCheck{Kind: t.kind, Target: t.name, Namespace: t.namespace, Node: t.node,
			OK: a.OK, LatencyMs: math.Round(a.LatencyMs*100) / 100, ErrorType: a.ErrorType}
		if a.OK {
			st.lastOK = at
		}
		if c.IsBad() {
			if st.streak == 0 {
				st.since = at
			}
			st.streak++
		} else {
			st.streak, st.since = 0, time.Time{}
		}
		c.BadStreak, c.BadSince, c.LastOKAt = st.streak, timeptr.OrNil(st.since), timeptr.OrNil(st.lastOK)
		out = append(out, c)
	}
	return out
}

// forget 已经不在的不再记着
func (b *endpointBook) forget(in *inputs) {
	keep := map[string]bool{}
	for _, t := range in.apiServers {
		keep[t.key()] = true
	}
	for _, t := range in.dns {
		keep[t.key()] = true
	}
	for k := range b.states {
		if !keep[k] {
			delete(b.states, k)
		}
	}
}
