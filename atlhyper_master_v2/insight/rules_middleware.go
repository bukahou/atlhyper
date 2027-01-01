package insight

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/middleware"
)

// OfMiddleware 中间件页顶上那句：最要紧的那一套怎样了；都好说几套都好，没有数的另说有几套。list 已经按要紧的在前排好
func OfMiddleware(list *model.MiddlewareList) *model.Insight {
	out := &model.Insight{Scope: phrases.ScopeMiddleware, Tone: model.ToneUnknown, Detail: []model.Phrase{}, Actions: []model.InsightAction{}}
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
		out.Headline = model.NewPhrase(phrases.CodeMiddlewareNotReported, nil)
	case list.State == model.MiddlewareOff:
		out.Headline = model.NewPhrase(phrases.CodeMiddlewareOff, nil)
		say(phrases.CodeMiddlewareNoneRead, unread)
	case list.Troubled > 0:
		worst := &list.Systems[0]
		out.Tone = worst.Status.Tone
		out.Headline = model.NewPhrase(phrases.CodeMiddlewareTrouble, map[string]any{"system": middleware.KindLabel(worst.Kind) + " " + worst.Namespace + "/" + worst.Name, "middlewareStatus": worst.Status.Code})
		out.Actions = append(out.Actions, model.InsightAction{Code: phrases.ActionViewMiddleware, Target: model.InsightTarget{Kind: "middleware", Ref: worst.ID}})
		say(phrases.CodeMiddlewareMore, list.Troubled-1)
		say(phrases.CodeMiddlewareUnread, unread)
	case read > 0:
		out.Tone, out.Headline = model.ToneOK, count(phrases.CodeMiddlewareFine, read)
		say(phrases.CodeMiddlewareUnread, unread)
	case unread > 0:
		out.Headline = count(phrases.CodeMiddlewareNoneRead, unread)
	case inTraces > 0:
		out.Headline = count(phrases.CodeMiddlewareOnlyTraces, inTraces)
		return out
	default:
		out.Headline = model.NewPhrase(phrases.CodeMiddlewareNone, nil)
	}
	say(phrases.CodeMiddlewareMoreTraces, inTraces)
	return out
}
