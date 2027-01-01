// Package tracesteps 一条链路的各段 → 画给人看的每一步（model.TraceSteps）：
// 一次调用在两边各记一段的合成一步、挨着的同一种小调用收在一起、时间按服务合计、请求经过了谁
package tracesteps

import (
	"cmp"
	"slices"

	"AtlHyper/model_v3/apm"
)

// serviceRef 链路里的一个服务
type serviceRef struct{ name, namespace, environment string }

func refOf(s *apm.Span) serviceRef {
	return serviceRef{name: s.ServiceName, namespace: s.Resource.Namespace(), environment: s.Resource.Environment}
}

// step 一步：caller 不为空时，是同一次调用在调用方记的那一段
type step struct {
	span, caller *apm.Span
	parent       *step
	inside       []*step
	depth        int
}

// outer 这一步在瀑布图上占多长：两边各记了一段的按调用方等了多久
func (s *step) outer() *apm.Span {
	if s.caller != nil {
		return s.caller
	}
	return s.span
}

func (s *step) failed() bool { return s.span.IsError() || s.caller != nil && s.caller.IsError() }

// buildSteps spans 是 apm.LayoutSpans 排好的（父在前）；返回各步，父在前、同一层按开始时间
func buildSteps(spans []apm.Span) []*step {
	children := map[string][]*apm.Span{}
	byID := map[string]bool{}
	for i := range spans {
		byID[spans[i].SpanId] = true
	}
	var roots []*apm.Span
	for i := range spans {
		s := &spans[i]
		if apm.IsRootSpan(s.SpanId, s.ParentSpanId, byID) {
			roots = append(roots, s)
		} else {
			children[s.ParentSpanId] = append(children[s.ParentSpanId], s)
		}
	}
	b := builder{children: children, seen: map[*apm.Span]bool{}}
	for _, r := range roots {
		b.walk(r, nil)
	}
	for i := range spans { // 环里没走到的照样带上
		b.walk(&spans[i], nil)
	}
	return b.out
}

type builder struct {
	children map[string][]*apm.Span
	seen     map[*apm.Span]bool
	out      []*step
}

func (b *builder) walk(s *apm.Span, parent *step) {
	if b.seen[s] {
		return
	}
	b.seen[s] = true
	inside := b.children[s.SpanId]
	n := &step{span: s, parent: parent}
	if callee := otherSide(s, inside); callee != nil {
		b.seen[callee] = true
		n.span, n.caller = callee, s
		inside = slices.Concat(inside, b.children[callee.SpanId])
		slices.SortStableFunc(inside, func(x, y *apm.Span) int { return cmp.Compare(x.OffsetMs, y.OffsetMs) })
	}
	if parent != nil {
		n.depth = parent.depth + 1
		parent.inside = append(parent.inside, n)
	}
	b.out = append(b.out, n)
	for _, c := range inside {
		b.walk(c, n)
	}
}

// otherSide 调用方的段里，被调的服务为同一次调用记的那一段；没有、或说不准是哪一段时为 nil
func otherSide(caller *apm.Span, inside []*apm.Span) *apm.Span {
	if caller.SpanKind != apm.SpanKindClient {
		return nil
	}
	var found *apm.Span
	for _, c := range inside {
		if c.SpanKind != apm.SpanKindServer || refOf(c) == refOf(caller) {
			continue
		}
		if found != nil {
			return nil // 重试：一次调用在对方留了几段，各写各的
		}
		found = c
	}
	return found
}

// ownMs 这一步自己花的时间：减去里面各步盖住的
func (s *step) ownMs() float64 {
	outer := s.outer()
	covered, reached, end := 0.0, outer.OffsetMs, outer.OffsetMs+outer.DurationMs
	inside := make([]*apm.Span, len(s.inside))
	for i, c := range s.inside {
		inside[i] = c.outer()
	}
	slices.SortFunc(inside, func(x, y *apm.Span) int { return cmp.Compare(x.OffsetMs, y.OffsetMs) })
	for _, c := range inside {
		from, to := max(c.OffsetMs, reached), min(c.OffsetMs+c.DurationMs, end)
		if to > from {
			covered, reached = covered+to-from, to
		}
	}
	return outer.DurationMs - covered
}
