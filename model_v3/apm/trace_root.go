package apm

import "time"

// trace_root.go 一条链路的根：父段不在这条链路里的段（没有父段、父段没上报、或上游只传了 traceparent 没上报自己）。
// 链路详情的瀑布图（LayoutSpans）与链路列表、错误样例的「根请求」都用这一个判法。
//
// ⛔ 不按「最早的入口段」认根：各节点时钟差几毫秒时，下游服务的入口段会比上游的早，根就认成了下游的那一段。

// IsRootSpan 父段不在这条链路里（ids 是这条链路里全部段的 SpanId）
func IsRootSpan(spanID, parentID string, ids map[string]bool) bool {
	return parentID == "" || parentID == spanID || !ids[parentID]
}

// RootCandidate 可能是根的一段
type RootCandidate struct {
	SpanID, ParentSpanID string
	Service, Operation   string
	Timestamp            time.Time
}

// PickRoot 根请求：候选里是根的那些中最早的一段（与链路详情排在最上面的那一段相同）；
// 候选里没有一段是根时（根那一段还没入库）取候选里最早的。ok = false 表示没有候选
func PickRoot(ids []string, cands []RootCandidate) (RootCandidate, bool) {
	if len(cands) == 0 {
		return RootCandidate{}, false
	}
	idSet := make(map[string]bool, len(ids))
	for _, id := range ids {
		idSet[id] = true
	}
	best, bestRoot := -1, false
	for i, c := range cands {
		root := IsRootSpan(c.SpanID, c.ParentSpanID, idSet)
		switch {
		case best < 0, root && !bestRoot, root == bestRoot && c.Timestamp.Before(cands[best].Timestamp):
			best, bestRoot = i, root
		}
	}
	return cands[best], true
}
