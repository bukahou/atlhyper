package tracesteps

import (
	"cmp"
	"math"
	"slices"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
)

// mostlyShare 一个服务的时间有这么大一部分花在同一处才说「主要是」
const mostlyShare = 0.5

// Of 一条链路的每一步；spans 是 apm.LayoutSpans 排好的
func Of(d *apm.TraceDetail) model.TraceSteps {
	steps := buildSteps(d.Spans)
	services, index := servicesOf(steps)
	slowest := apm.SlowestOwnSpan(d.Spans, d.DurationMs)
	onPath := map[string]bool{}
	for _, id := range apm.SlowPathOf(d.Spans).SpanIDs {
		onPath[id] = true
	}
	out := model.TraceSteps{Services: services, Steps: make([]model.TraceStep, len(steps)), Runs: runsOf(steps)}
	for i, s := range steps {
		out.Steps[i] = viewOf(s, index[refOf(s.span)])
		is := func(match func(id string) bool) bool {
			return match(s.span.SpanId) || s.caller != nil && match(s.caller.SpanId)
		}
		out.Steps[i].Slowest = slowest != "" && is(func(id string) bool { return id == slowest })
		out.Steps[i].OnSlowPath = is(func(id string) bool { return onPath[id] })
		if !out.Steps[i].OnSlowPath {
			out.Others.Steps++
			out.Others.Ms += s.ownMs()
		}
	}
	out.Others.Ms = round(out.Others.Ms)
	out.Path = pathOf(steps, out.Steps)
	return out
}

func round(ms float64) float64 { return math.Round(ms*100) / 100 }

func viewOf(s *step, service int) model.TraceStep {
	outer := s.outer()
	out := model.TraceStep{ID: s.span.SpanId, Depth: s.depth, Kind: kindOf(s), Service: service, OffsetMs: outer.OffsetMs, DurationMs: outer.DurationMs, Failed: s.failed()}
	if s.caller != nil {
		out.CallerID = s.caller.SpanId
		callee := s.span.DurationMs
		out.CalleeMs = &callee
	}
	out.Target, out.Mark = targetOf(s.span, out.Kind)
	out.Text, out.FullText = textOf(s.span)
	return out
}

func kindOf(s *step) string {
	switch {
	case s.span.DB != nil:
		return model.TraceStepDatabase
	case s.caller != nil, s.span.SpanKind == apm.SpanKindServer, s.span.SpanKind == apm.SpanKindConsumer:
		return model.TraceStepService
	case s.span.SpanKind == apm.SpanKindClient, s.span.SpanKind == apm.SpanKindProducer:
		return model.TraceStepExternal
	case s.parent == nil:
		return model.TraceStepService
	}
	return model.TraceStepInternal
}

// servicesOf 各服务花的时间，多的在前；index 是每个服务排在第几个
func servicesOf(steps []*step) ([]model.TraceService, map[serviceRef]int) {
	type spent struct{ total, database, external float64 }
	by := map[serviceRef]*spent{}
	var order []serviceRef
	sum := 0.0
	for _, s := range steps {
		ref, own := refOf(s.span), s.ownMs()
		if by[ref] == nil {
			by[ref] = &spent{}
			order = append(order, ref)
		}
		by[ref].total += own
		sum += own
		switch kindOf(s) {
		case model.TraceStepDatabase:
			by[ref].database += own
		case model.TraceStepExternal:
			by[ref].external += own
		}
	}
	slices.SortStableFunc(order, func(x, y serviceRef) int { return cmp.Compare(by[y].total, by[x].total) })
	out, index := make([]model.TraceService, len(order)), map[serviceRef]int{}
	for i, ref := range order {
		p := by[ref]
		index[ref] = i
		out[i] = model.TraceService{Name: ref.name, Namespace: ref.namespace, Environment: ref.environment, Ms: round(p.total)}
		if sum > 0 {
			out[i].Pct = math.Round(p.total / sum * 100)
		}
		switch {
		case p.total <= 0:
		case p.database >= p.total*mostlyShare:
			out[i].Mostly = model.TraceMostlyDatabase
		case p.external >= p.total*mostlyShare:
			out[i].Mostly = model.TraceMostlyExternal
		case p.total-p.database-p.external >= p.total*mostlyShare:
			out[i].Mostly = model.TraceMostlyOwn
		}
	}
	return out, index
}
