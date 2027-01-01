package insight

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

// ErrorsSource 错误页的数据：就是这一页自己显示的列表（errorgroups.Service 满足）
type ErrorsSource interface {
	List(ctx context.Context, q errorgroups.ListQuery) (*model.ErrorGroupList, error)
}

// 与错误页同一个对齐：终点对齐到 30 秒、最多 7 天，页面随后来要结论时落到同一个查询上（缓存）
const (
	errorsAlignTo     = 30 * time.Second
	errorsMaxWindow   = 7 * 24 * time.Hour
	errorsTopActionsN = 1
)

func errorsWindow(req Request) (time.Time, time.Time) {
	span := req.To.Sub(req.From)
	if span > errorsMaxWindow {
		span = errorsMaxWindow
	}
	to := req.To.UTC().Truncate(errorsAlignTo)
	return to.Add(-span), to
}

// buildErrors 错误页：几种、共几次；新出现 / 又出现 / 变多各几种；出现最多的服务；按钮去最多的那一种或它同时的事件。
// 页面按服务（命名空间，服务名）、类别、环境筛时结论也按同样的筛（与页面的四个数、列表同一个范围）；状态标签不筛（四个数也不随它变）
func buildErrors(ctx context.Context, src ErrorsSource, req Request) (*model.Insight, error) {
	if c := req.ErrorClass; c != "" && c != model.ErrorClassServer && c != model.ErrorClassClient {
		return nil, fmt.Errorf("%w: class 只能是 server 或 client", ErrInvalidParams)
	}
	from, to := errorsWindow(req)
	l, err := src.List(ctx, errorgroups.ListQuery{ClusterID: req.ClusterID, From: from, To: to, Service: req.Service, Namespace: req.Namespace, Class: req.ErrorClass, Env: req.Env, EnvGroup: req.EnvGroup})
	if err != nil {
		return nil, err
	}
	return withSpan(errorsInsight(l, req.ErrorClass), to.Sub(from)), nil
}

// errorsInsight class 为空 = 两类都看；选了一类时几种、几次、出现最多的服务都只算这一类（List 已按类别汇总），
// 服务端的不再提调用方的问题，调用方的语气不变（只看服务端的）
func errorsInsight(l *model.ErrorGroupList, class string) *model.Insight {
	out := &model.Insight{Tone: model.ToneOK, Detail: []model.Phrase{}, Actions: []model.InsightAction{}}
	if l.Summary.Kinds == 0 {
		out.Headline = model.NewPhrase(phrases.CodeErrorsNone, nil)
		return out
	}
	out.Headline = model.NewPhrase(phrases.CodeErrorsSome, map[string]any{"kinds": l.Summary.Kinds, "occurrences": l.Summary.Occurrences})
	// 几种新出现 / 又出现 / 变多与页面的筛选、卡片同一个数（两类都算）；语气只看服务端的：
	// 调用方的问题（4xx、被退回）对调用方而言没成功，但不等于服务坏了
	c, client := l.Summary.ByState, l.Summary.ByClass.Client.ByState
	switch {
	case c.New > 0 && client.New > 0 && class == "":
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeErrorsFreshClient, map[string]any{"n": c.New, "client": client.New}))
	case c.New > 0:
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeErrorsFresh, map[string]any{"n": c.New}))
	}
	if c.Back > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeErrorsBack, map[string]any{"n": c.Back, "quietHours": l.Rules.QuietHours}))
	}
	if c.Rising > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeErrorsRising, map[string]any{"n": c.Rising, "factor": l.Rules.RisingFactor, "days": l.Rules.BaselineDays}))
	}
	srv := l.Summary.ByClass.Server
	switch {
	case class != model.ErrorClassClient && srv.ByState.New+srv.ByState.Back+srv.ByState.Rising > 0:
		out.Tone = model.ToneWarn
	case class == model.ErrorClassClient || srv.Kinds == 0 || c.New+c.Back+c.Rising > 0:
	case l.Rules.RisingApplies:
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeErrorsCalm, nil))
	default:
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeErrorsOld, nil))
	}
	if cl := l.Summary.ByClass.Client; class != model.ErrorClassServer && cl.Kinds > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeErrorsClient, map[string]any{"kinds": cl.Kinds, "occurrences": cl.Occurrences}))
	}
	if l.Summary.TopService != "" && l.Summary.Occurrences > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeErrorsTop, map[string]any{
			"service": l.Summary.TopService, "pct": l.Summary.TopServicePct,
		}))
	}
	// 按钮：新出现 / 又出现里最多的那一种同时有事件就去事件，否则去次数最多的那一种
	for _, it := range l.Items {
		if it.Class != model.ErrorClassClient && (it.State == model.ErrorStateNew || it.State == model.ErrorStateBack) && it.IncidentID != "" {
			out.Actions = append(out.Actions, model.InsightAction{Code: phrases.ActionViewIncident, Target: model.InsightTarget{Kind: "incident", Ref: it.IncidentID}})
			return out
		}
	}
	if len(l.Items) >= errorsTopActionsN {
		top := l.Items[0]
		for _, it := range l.Items { // 次数最多的服务端那一种；全是调用方的问题时取次数最多的
			if it.Class != model.ErrorClassClient {
				top = it
				break
			}
		}
		out.Actions = append(out.Actions, model.InsightAction{Code: phrases.ActionViewError, Target: model.InsightTarget{Kind: "error", Ref: top.Fingerprint}})
	}
	return out
}
