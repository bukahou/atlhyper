package tracesteps

import (
	"cmp"
	"math"
	"slices"

	"AtlHyper/model_v3/apm"
)

// OwnDurations 每一段自己花的时间（减去里面各段盖住的），毫秒，与 spans 同序
func OwnDurations(spans []apm.Span) []float64 {
	children := map[string][]apm.Span{}
	for _, s := range spans {
		if s.ParentSpanId != "" && s.ParentSpanId != s.SpanId {
			children[s.ParentSpanId] = append(children[s.ParentSpanId], s)
		}
	}
	own := make([]float64, len(spans))
	for i, s := range spans {
		own[i] = s.DurationMs - coveredMs(s, children[s.SpanId])
	}
	return own
}

// 一段自己花的时间算在哪里（SpanSpentAt）
const (
	SpentInProcess  = "process"    // 进程自己：收请求的段、内部的段里，不在任何下一段里的时间
	SpentInDatabase = "database"   // 等数据库回来
	SpentDownstream = "downstream" // 等被调方回来，被调方自己没有记录
	SpentBetween    = "between"    // 调用方等到的比被调方自己记的多出来的：网络、连接、排队
)

// TraceSpent 一条链路里花在一处的时间：Service 是记下这段时间的服务，Peer 是等的谁（进程自己时为空）
type TraceSpent struct {
	Where     string  `json:"where"`
	Service   string  `json:"service"`
	Namespace string  `json:"namespace,omitempty"`
	Peer      string  `json:"peer,omitempty"`
	Ms        float64 `json:"ms"`
	Spans     int     `json:"spans"`
}

// TraceSpentAt 整条链路的时间花在哪：各段自己花的时间按「哪个服务、在进程里还是在等谁」合起来，多的在前。
// 同时进行的几段各算各的，加起来可以比整条链路长
func TraceSpentAt(spans []apm.Span) []TraceSpent {
	own := OwnDurations(spans)
	parents := map[string]bool{}
	for _, s := range spans {
		parents[s.ParentSpanId] = true
	}
	type place struct{ where, service, namespace, peer string }
	at := map[place]int{}
	out := []TraceSpent{}
	for i, s := range spans {
		p := place{where: spentWhere(s, parents[s.SpanId]), service: s.ServiceName, namespace: s.Resource.NamespaceName}
		if p.where != SpentInProcess {
			p.peer = peerNameOf(s)
		}
		j, seen := at[p]
		if !seen {
			j = len(out)
			at[p] = j
			out = append(out, TraceSpent{Where: p.where, Service: p.service, Namespace: p.namespace, Peer: p.peer})
		}
		out[j].Ms += own[i]
		out[j].Spans++
	}
	for i := range out {
		out[i].Ms = math.Round(out[i].Ms*100) / 100
	}
	slices.SortStableFunc(out, func(a, b TraceSpent) int { return cmp.Compare(b.Ms, a.Ms) })
	return out
}

func spentWhere(s apm.Span, hasInside bool) string {
	switch {
	case s.DB != nil:
		return SpentInDatabase
	case s.SpanKind != apm.SpanKindClient && s.SpanKind != apm.SpanKindProducer:
		return SpentInProcess
	case hasInside:
		return SpentBetween
	}
	return SpentDownstream
}

// peerNameOf 调用一侧的段在等谁：数据库的种类与库名，或被调的服务，没有时是地址
func peerNameOf(s apm.Span) string {
	switch {
	case s.DB != nil:
		return apm.DatabaseNodeName(s.DB.System, s.DB.Name)
	case s.Peer == nil:
		return ""
	case s.Peer.Service != "":
		return s.Peer.Service
	}
	return s.Peer.Address
}
