package tracesteps

import (
	"strconv"

	"AtlHyper/atlhyper_master/shared/model"
)

// pathOf 请求经过了谁：每个服务一块，用到的数据库、外面的对方每种一块；同一个服务里面的步不画
func pathOf(steps []*step, views []model.TraceStep) model.TracePath {
	b := pathBuilder{nodes: map[string]int{}, links: map[[2]string]int{}, out: model.TracePath{Nodes: []model.TracePathNode{}, Links: []model.TracePathLink{}}}
	owner := map[*step]int{} // 每一步是哪个服务做的
	for i, s := range steps {
		v := views[i]
		owner[s] = v.Service
		key, from := b.service(v.Service), ""
		if s.parent != nil {
			from = b.service(owner[s.parent])
		}
		if v.Kind == model.TraceStepDatabase || v.Kind == model.TraceStepExternal {
			key, from = b.node(model.TracePathNode{Key: v.Kind + ":" + v.Target, Kind: v.Kind, Service: -1, Target: v.Target, Mark: v.Mark}), key
		}
		n := &b.out.Nodes[b.nodes[key]]
		n.Failed, n.Slowest = n.Failed || v.Failed, n.Slowest || v.Slowest
		if from != "" && from != key {
			b.link(from, key, v.DurationMs)
		}
	}
	for _, l := range b.out.Links {
		n := &b.out.Nodes[b.nodes[l.Target]]
		n.Calls, n.WaitMs = n.Calls+l.Count, round(n.WaitMs+l.Ms)
	}
	setColumns(&b.out, b.nodes)
	return b.out
}

type pathBuilder struct {
	nodes map[string]int
	links map[[2]string]int
	out   model.TracePath
}

func (b *pathBuilder) service(i int) string {
	return b.node(model.TracePathNode{Key: "service:" + strconv.Itoa(i), Kind: model.TraceStepService, Service: i})
}

func (b *pathBuilder) node(n model.TracePathNode) string {
	if _, ok := b.nodes[n.Key]; !ok {
		b.nodes[n.Key] = len(b.out.Nodes)
		b.out.Nodes = append(b.out.Nodes, n)
	}
	return n.Key
}

func (b *pathBuilder) link(source, target string, ms float64) {
	k := [2]string{source, target}
	i, ok := b.links[k]
	if !ok {
		i = len(b.out.Links)
		b.links[k] = i
		b.out.Links = append(b.out.Links, model.TracePathLink{Source: source, Target: target})
	}
	b.out.Links[i].Count++
	b.out.Links[i].Ms = round(b.out.Links[i].Ms + ms)
}

// setColumns 每一块排在第几列：比最靠右的、调它的那一块再往右一列；绕回来的调用不算
func setColumns(p *model.TracePath, at map[string]int) {
	after := map[int][]int{}
	for _, l := range p.Links {
		after[at[l.Source]] = append(after[at[l.Source]], at[l.Target])
	}
	onWay := make([]bool, len(p.Nodes))
	var push func(i, column int)
	push = func(i, column int) {
		if onWay[i] || column < p.Nodes[i].Column || column == p.Nodes[i].Column && column > 0 {
			return
		}
		p.Nodes[i].Column = column
		onWay[i] = true
		for _, next := range after[i] {
			push(next, column+1)
		}
		onWay[i] = false
	}
	entered := map[int]bool{}
	for _, l := range p.Links {
		entered[at[l.Target]] = true
	}
	for i := range p.Nodes {
		if !entered[i] {
			push(i, 0)
		}
	}
	if len(p.Nodes) > 0 && len(entered) == len(p.Nodes) {
		push(0, 0)
	}
	for _, n := range p.Nodes {
		p.Columns = max(p.Columns, n.Column+1)
	}
}
