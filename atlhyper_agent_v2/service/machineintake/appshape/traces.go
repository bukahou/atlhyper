package appshape

import (
	"time"

	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	common "go.opentelemetry.io/proto/otlp/common/v1"
	resource "go.opentelemetry.io/proto/otlp/resource/v1"
	trace "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	"AtlHyper/atlhyper_agent_v2/service/machineintake/otlpbody"
	"AtlHyper/atlhyper_agent_v2/service/machineintake/quota"
)

// maxTraceState W3C 规定的最长；更长的不要，截一半会写坏
const maxTraceState = 512

type spanAt struct {
	span *trace.Span
	item int // 属于第几份
}

type scopeSpans struct {
	resource *resource.Resource
	scope    *common.InstrumentationScope
	spans    []spanAt
}

// Traces 整理一批链路。同一条链路在这一批里的几段是一份
func Traces(body []byte, encoding string, from Sender, now time.Time) (Batch, error) {
	var req coltrace.ExportTraceServiceRequest
	if err := otlpbody.Decode(body, encoding, &req); err != nil {
		return Batch{}, err
	}
	var groups []scopeSpans
	var items []quota.Item
	type share struct {
		trace   string
		refused bool
	}
	itemOf := map[share]int{}
	for _, rs := range req.ResourceSpans {
		who := identify(rs.Resource, from)
		for _, ss := range rs.ScopeSpans {
			group := scopeSpans{resource: who.resource, scope: tidyScope(ss.Scope)}
			for _, s := range ss.Spans {
				span, at, ok := tidySpan(s, now)
				if !ok {
					continue
				}
				of := share{string(span.TraceId), who.refused}
				i, seen := itemOf[of]
				if !seen {
					i = len(items)
					itemOf[of] = i
					items = append(items, quota.Item{At: at, Refused: who.refused})
				}
				items[i].Size, items[i].Count = items[i].Size+int64(proto.Size(span)), items[i].Count+1
				group.spans = append(group.spans, spanAt{span, i})
			}
			groups = append(groups, group)
		}
	}
	return Batch{items: items, encode: func(keep []bool) proto.Message {
		out := &coltrace.ExportTraceServiceRequest{}
		for _, g := range groups {
			var spans []*trace.Span
			for _, s := range g.spans {
				if keep[s.item] {
					spans = append(spans, s.span)
				}
			}
			if len(spans) > 0 {
				out.ResourceSpans = append(out.ResourceSpans, &trace.ResourceSpans{Resource: g.resource, ScopeSpans: []*trace.ScopeSpans{{Scope: g.scope, Spans: spans}}})
			}
		}
		return out
	}}, nil
}

func tidyScope(in *common.InstrumentationScope) *common.InstrumentationScope {
	if in == nil {
		return nil
	}
	return &common.InstrumentationScope{Name: otlpbody.Tidy(in.Name, maxWord), Version: otlpbody.Tidy(in.Version, maxWord)}
}

func tidySpan(in *trace.Span, now time.Time) (*trace.Span, time.Time, bool) {
	start, ok := moment(in.GetStartTimeUnixNano(), now)
	end, endOK := moment(in.GetEndTimeUnixNano(), now)
	switch {
	case !ok, !endOK, in.StartTimeUnixNano == 0, in.EndTimeUnixNano == 0, end.Before(start):
		return nil, start, false
	case len(in.TraceId) != traceIDLength, len(in.SpanId) != spanIDLength, len(in.ParentSpanId) != 0 && len(in.ParentSpanId) != spanIDLength:
		return nil, start, false
	}
	out := &trace.Span{
		TraceId: in.TraceId, SpanId: in.SpanId, ParentSpanId: in.ParentSpanId, Flags: in.Flags,
		Name: otlpbody.Tidy(in.Name, maxName), StartTimeUnixNano: in.StartTimeUnixNano, EndTimeUnixNano: in.EndTimeUnixNano,
		Attributes: tidyAttributes(in.Attributes, maxAttributes, maxValue),
	}
	if _, known := trace.Span_SpanKind_name[int32(in.Kind)]; known {
		out.Kind = in.Kind
	}
	if len(in.TraceState) <= maxTraceState {
		out.TraceState = otlpbody.Tidy(in.TraceState, maxTraceState)
	}
	if in.Status != nil {
		out.Status = &trace.Status{Message: otlpbody.Tidy(in.Status.Message, maxValue)}
		if _, known := trace.Status_StatusCode_name[int32(in.Status.Code)]; known {
			out.Status.Code = in.Status.Code
		}
	}
	for _, e := range in.Events[:min(len(in.Events), maxInside)] {
		out.Events = append(out.Events, &trace.Span_Event{TimeUnixNano: e.GetTimeUnixNano(), Name: otlpbody.Tidy(e.GetName(), maxWord), Attributes: tidyAttributes(e.GetAttributes(), maxLabels, maxValue)})
	}
	for _, l := range in.Links[:min(len(in.Links), maxInside)] {
		if len(l.GetTraceId()) == traceIDLength && len(l.GetSpanId()) == spanIDLength {
			out.Links = append(out.Links, &trace.Span_Link{TraceId: l.TraceId, SpanId: l.SpanId, Attributes: tidyAttributes(l.Attributes, maxLabels, maxWord)})
		}
	}
	return out, start, true
}
