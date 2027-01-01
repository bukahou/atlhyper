package genai

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/apm"
)

// uses_insight.go 「AI 应用」页顶上那句

// lastCallOf 最近 7 天里最后一次调用是哪一次；没有、或旧版 Station 没有给出时为 nil
func lastCallOf(daily []apm.GenAIDailyUsage) *apm.GenAIDailyUsage {
	var last *apm.GenAIDailyUsage
	for i := range daily {
		if d := &daily[i]; d.Last != nil && (last == nil || d.Last.At.After(last.Last.At)) {
			last = d
		}
	}
	return last
}

func viewCall(service, traceID, spanID string) model.InsightAction {
	return model.InsightAction{Code: phrases.ActionViewAICall, Target: model.InsightTarget{Kind: "ai_call", Ref: service + "/" + traceID + "/" + spanID}}
}

// usesInsight 顶上那句：没有调用（最近一次是什么时候）/ 有几次没做完、多半为什么 / 都做完了；补充句：只统计了一部分。
// 用了多少、多慢不在这里说，下面的图上写着
func usesInsight(u *model.GenAIUses, last *apm.GenAIDailyUsage) model.Insight {
	out := model.Insight{Scope: phrases.ScopeAIApps, Tone: model.ToneOK, Detail: []model.Phrase{}, Actions: []model.InsightAction{}}
	s := u.Summary
	switch {
	case !u.Instrumented:
		out.Tone = model.ToneUnknown
		out.Headline = model.NewPhrase(phrases.CodeAIAppsNotInstrumented, nil)
	case s.Calls == 0:
		out.Tone = model.ToneUnknown
		out.Headline = model.NewPhrase(phrases.CodeAIAppsNone, nil)
		if last != nil {
			use := useOf(last.Service, last.Namespace, last.Environment, last.Agent, last.EntrySpan)
			out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeAIAppsLast, map[string]any{"at": last.Last.At.UTC().Format(time.RFC3339), "service": use.Service, "useKey": use.Key}))
			out.Actions = append(out.Actions, viewCall(use.Service, last.Last.TraceID, last.Last.SpanID))
		}
	case s.Errors > 0 && len(u.ErrorReasons) > 0:
		out.Tone = model.ToneWarn
		out.Headline = model.NewPhrase(phrases.CodeAIAppsErrors, map[string]any{"calls": s.Calls, "count": s.Errors, "reasonCode": u.ErrorReasons[0].Code})
	default:
		out.Headline = model.NewPhrase(phrases.CodeAIAppsOK, map[string]any{"calls": s.Calls})
	}
	if u.Truncated && s.Calls > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeAIAppsTruncated, map[string]any{"calls": s.Calls}))
	}
	return out
}
