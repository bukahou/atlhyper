package insight

import (
	"context"
	"math"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/apm"
)

// TraceSource 一条链路的详情（与链路详情页同一个查询、同一份缓存；网关的观测处理器满足）
type TraceSource interface {
	TraceDetail(ctx context.Context, clusterID, traceID string) (*apm.TraceDetail, error)
}

// buildTrace 链路详情：出错了就说最早出错的那一段；否则说自身耗时最长的一段；补一句整条链路的样子
func buildTrace(ctx context.Context, src TraceSource, req Request) (*model.Insight, error) {
	if req.Key == "" {
		return nil, ErrNotFound
	}
	d, err := src.TraceDetail(ctx, req.ClusterID, req.Key)
	if err != nil {
		return nil, err
	}
	if d == nil || len(d.Spans) == 0 {
		return nil, ErrNotFound
	}
	return traceInsight(d), nil
}

func traceInsight(d *apm.TraceDetail) *model.Insight {
	out := &model.Insight{Tone: model.ToneOK, Detail: []model.Phrase{}, Actions: []model.InsightAction{}}
	if failed := firstFailed(d.Spans); failed != nil {
		out.Tone = model.ToneCrit
		msg := failed.StatusMessage
		if failed.Error != nil && failed.Error.Message != "" {
			msg = failed.Error.Message
		}
		out.Headline = model.NewPhrase(phrases.CodeTraceFailed, map[string]any{"service": failed.ServiceName, "operation": failed.OperationName()})
		if msg != "" {
			out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeTraceMessage, map[string]any{"message": msg}))
		}
		out.Actions = append(out.Actions, serviceAction(failed)...)
	} else if slow, self := slowestSelf(d.Spans); slow != nil {
		pct := 0.0
		if d.DurationMs > 0 {
			pct = math.Round(self / d.DurationMs * 100)
		}
		out.Headline = model.NewPhrase(phrases.CodeTraceSlowest, map[string]any{"service": slow.ServiceName, "operation": slow.OperationName(), "selfMs": math.Round(self), "pct": pct})
		out.Actions = append(out.Actions, serviceAction(slow)...)
	}
	out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeTraceShape, map[string]any{"durationMs": math.Round(d.DurationMs), "spans": d.SpanCount, "services": d.ServiceCount}))
	return out
}

// firstFailed 时间最早的出错段
func firstFailed(spans []apm.Span) *apm.Span {
	var first *apm.Span
	for i := range spans {
		s := &spans[i]
		if s.IsError() && (first == nil || s.Timestamp.Before(first.Timestamp)) {
			first = s
		}
	}
	return first
}

// slowestSelf 自身耗时（本段时长减去直接子段时长之和，不小于 0）最长的一段
func slowestSelf(spans []apm.Span) (*apm.Span, float64) {
	children := map[string]float64{}
	for _, s := range spans {
		if s.ParentSpanId != "" {
			children[s.ParentSpanId] += s.DurationMs
		}
	}
	var best *apm.Span
	bestSelf := -1.0
	for i := range spans {
		s := &spans[i]
		self := math.Max(0, s.DurationMs-children[s.SpanId])
		if self > bestSelf {
			best, bestSelf = s, self
		}
	}
	return best, bestSelf
}

// serviceAction 去看这一段所在的服务；链路里没有命名空间时不给（拼不出服务详情的地址）
func serviceAction(s *apm.Span) []model.InsightAction {
	if s.Resource.NamespaceName == "" || s.ServiceName == "" {
		return nil
	}
	return []model.InsightAction{{Code: phrases.ActionViewService, Target: model.InsightTarget{Kind: "service", Ref: s.Resource.NamespaceName + "/" + s.ServiceName}}}
}
