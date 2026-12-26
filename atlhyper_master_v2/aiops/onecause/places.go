package onecause

import (
	"cmp"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
)

// places.go 先按已经知道的归成一处处

// place 一处：挂在同一个源头下面的、同一组的、说同一个对象的几起
type place struct {
	all  []*Incident
	tops []*Incident // 没有挂在别人下面的
	from time.Time   // tops 里最早坏起的
}

// placesOf 归成一处处，按坏起的先后
func placesOf(open []Incident) []*place {
	parent := make([]int, len(open))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		if parent[i] != i {
			parent[i] = find(parent[i])
		}
		return parent[i]
	}
	first := map[string]int{}
	join := func(key string, i int) {
		if j, ok := first[key]; ok {
			parent[find(i)] = find(j)
			return
		}
		first[key] = i
	}
	for i, inc := range open {
		join("id "+inc.ID, i)
	}
	for i, inc := range open {
		if inc.Root != "" {
			join("id "+inc.Root, i)
		}
		if inc.Group != "" {
			join("group "+inc.Group, i)
		}
		if inc.Object != "" && !inc.Logs {
			join("object "+inc.Object, i)
		}
	}
	by := map[int]*place{}
	var out []*place
	for i := range open {
		root := find(i)
		p := by[root]
		if p == nil {
			p = &place{}
			by[root] = p
			out = append(out, p)
		}
		p.all = append(p.all, &open[i])
	}
	for _, p := range out {
		p.settle()
	}
	slices.SortStableFunc(out, func(a, b *place) int {
		return cmp.Or(a.from.Compare(b.from), cmp.Compare(a.tops[0].Subject, b.tops[0].Subject))
	})
	return out
}

// settle 找出最上面的几起与最早坏起的时刻。源头已经好了、不在这份清单里的，自己就是最上面的
func (p *place) settle() {
	here := map[string]bool{}
	for _, inc := range p.all {
		here[inc.ID] = true
	}
	for _, inc := range p.all {
		if inc.Root == "" || !here[inc.Root] {
			p.tops = append(p.tops, inc)
		}
	}
	if len(p.tops) == 0 { // 绕成了一圈
		p.tops = p.all
	}
	slices.SortStableFunc(p.tops, func(a, b *Incident) int {
		return cmp.Or(a.StartedAt.Compare(b.StartedAt), cmp.Compare(a.Subject, b.Subject), cmp.Compare(a.ID, b.ID))
	})
	p.from = p.tops[0].StartedAt
}

func (p *place) any(is func(*Incident) bool) bool { return slices.ContainsFunc(p.all, is) }

// onlyEntries 只是从外面打不开，背后的东西都好着
func (p *place) onlyEntries() bool {
	return !slices.ContainsFunc(p.tops, func(inc *Incident) bool { return !inc.Unreachable })
}

// group 这一处已经在哪一组、是哪一种；几组时取最早坏起的那一起所在的
func (p *place) group(kinds ...string) (id, kind string) {
	for _, inc := range p.tops {
		if inc.Group != "" && slices.Contains(kinds, inc.Kind) {
			return inc.Group, inc.Kind
		}
	}
	return "", ""
}

// settled 已经知道是怎么回事的：节点带的、同一次发布带的、计划内的
func (p *place) settled() bool {
	id, _ := p.group(model.CoGroupKindNode, model.CoGroupKindRelease)
	return id != "" || p.any(func(inc *Incident) bool { return inc.Node || inc.Planned })
}

// counts 拿得来凑数：有一起不轻的，坏起的时刻说得准
func (p *place) counts() bool {
	return !p.settled() && !p.onlyLogs() && slices.ContainsFunc(p.tops, func(inc *Incident) bool { return !inc.Slight && !inc.Vague && !inc.Logs })
}

func (p *place) onlyLogs() bool {
	return !slices.ContainsFunc(p.tops, func(inc *Incident) bool { return !inc.Logs })
}
