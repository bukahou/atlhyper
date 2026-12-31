package insight

import (
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/middleware"
)

// 中间件页（随清单一起给，不单独取）
const (
	CodeMiddlewareNone        = "middleware.none"         // {}：在看，一套都没有认出来
	CodeMiddlewareNotReported = "middleware.not_reported" // {}：Station 没有报这一项
	CodeMiddlewareOff         = "middleware.off"          // {}：自动采集关着
	CodeMiddlewareTrouble     = "middleware.trouble"      // {system, middlewareStatus}：最要紧的那一套怎样了
	CodeMiddlewareMore        = "middleware.more"         // {count}：另有几套也有事
	CodeMiddlewareFine        = "middleware.fine"         // {count}：有数的几套都正常
	CodeMiddlewareNoneRead    = "middleware.none_read"    // {count}：认出来几套，都没有它自己的数
	CodeMiddlewareUnread      = "middleware.unread"       // {count}：另有几套没有它自己的数
	CodeMiddlewareOnlyTraces  = "middleware.only_traces"  // {count}：一套都没有认出来，几处只从链路里看得到
	CodeMiddlewareMoreTraces  = "middleware.more_traces"  // {count}：另有几处只从链路里看得到
)

// OfMiddleware 中间件页顶上那句：最要紧的那一套怎样了；都好说几套都好，没有数的另说有几套。list 已经按要紧的在前排好
func OfMiddleware(list *model.MiddlewareList) *model.Insight {
	out := &model.Insight{Scope: ScopeMiddleware, Tone: model.ToneUnknown, Detail: []model.Phrase{}, Actions: []model.InsightAction{}}
	read, unread, inTraces := 0, 0, 0
	for i := range list.Systems {
		switch one := &list.Systems[i]; {
		case one.TracesOnly != nil:
			inTraces++
		case one.Status.Tone == model.ToneUnknown:
			unread++
		default:
			read++
		}
	}
	count := func(code string, n int) model.Phrase { return model.NewPhrase(code, map[string]any{"count": n}) }
	say := func(code string, n int) {
		if n > 0 {
			out.Detail = append(out.Detail, count(code, n))
		}
	}
	switch {
	case list.State == model.MiddlewareNotReported:
		out.Headline = model.NewPhrase(CodeMiddlewareNotReported, nil)
	case list.State == model.MiddlewareOff:
		out.Headline = model.NewPhrase(CodeMiddlewareOff, nil)
		say(CodeMiddlewareNoneRead, unread)
	case list.Troubled > 0:
		worst := &list.Systems[0]
		out.Tone = worst.Status.Tone
		out.Headline = model.NewPhrase(CodeMiddlewareTrouble, map[string]any{"system": middleware.KindLabel(worst.Kind) + " " + worst.Namespace + "/" + worst.Name, "middlewareStatus": worst.Status.Code})
		out.Actions = append(out.Actions, model.InsightAction{Code: ActionViewMiddleware, Target: model.InsightTarget{Kind: "middleware", Ref: worst.ID}})
		say(CodeMiddlewareMore, list.Troubled-1)
		say(CodeMiddlewareUnread, unread)
	case read > 0:
		out.Tone, out.Headline = model.ToneOK, count(CodeMiddlewareFine, read)
		say(CodeMiddlewareUnread, unread)
	case unread > 0:
		out.Headline = count(CodeMiddlewareNoneRead, unread)
	case inTraces > 0:
		out.Headline = count(CodeMiddlewareOnlyTraces, inTraces)
		return out
	default:
		out.Headline = model.NewPhrase(CodeMiddlewareNone, nil)
	}
	say(CodeMiddlewareMoreTraces, inTraces)
	return out
}
