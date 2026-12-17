package insight

import (
	"context"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/errorgroups"
	"AtlHyper/atlhyper_master_v2/model"
)

// ErrorsSource 错误页与错误详情的数据：就是这两页自己显示的列表与详情（errorgroups.Service 满足）
type ErrorsSource interface {
	List(ctx context.Context, q errorgroups.ListQuery) (*model.ErrorGroupList, error)
	Detail(ctx context.Context, q errorgroups.DetailQuery) (*model.ErrorGroupDetail, error)
}

// IncidentSubjectSource 事件编号 → 主体的名字（错误详情的结论写「和 X 的事件同时」）；查不到为空串
type IncidentSubjectSource interface {
	IncidentSubjectName(ctx context.Context, incidentID string) string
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
	l, err := src.List(ctx, errorgroups.ListQuery{ClusterID: req.ClusterID, From: from, To: to, Service: req.Service, Namespace: req.Namespace, Class: req.ErrorClass, Env: req.Env})
	if err != nil {
		return nil, err
	}
	return withSpan(errorsInsight(l, req.ErrorClass), to.Sub(from)), nil
}

// errorsInsight class 为空 = 两类都看；选了一类时几种、几次、出现最多的服务都只算这一类（List 已按类别汇总），
// 服务端的不再提调用方的问题，调用方的不说新出现 / 又出现 / 变多（那些只看服务端的）
func errorsInsight(l *model.ErrorGroupList, class string) *model.Insight {
	out := &model.Insight{Tone: model.ToneOK, Detail: []model.Phrase{}, Actions: []model.InsightAction{}}
	if l.Summary.Kinds == 0 {
		out.Headline = model.NewPhrase(CodeErrorsNone, nil)
		return out
	}
	out.Headline = model.NewPhrase(CodeErrorsSome, map[string]any{"kinds": l.Summary.Kinds, "occurrences": l.Summary.Occurrences})
	// 新出现 / 又出现 / 变多与语气只看服务端的：调用方的问题（4xx、被退回）对调用方而言没成功，但不等于服务坏了
	var c model.ErrorStateCounts
	if class != model.ErrorClassClient {
		c = l.Summary.ByClass.Server.ByState
	}
	if c.New > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(CodeErrorsFresh, map[string]any{"n": c.New}))
	}
	if c.Back > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(CodeErrorsBack, map[string]any{"n": c.Back, "quietHours": l.Rules.QuietHours}))
	}
	if c.Rising > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(CodeErrorsRising, map[string]any{"n": c.Rising, "factor": l.Rules.RisingFactor, "days": l.Rules.BaselineDays}))
	}
	if c.New+c.Back+c.Rising > 0 {
		out.Tone = model.ToneWarn
	} else if class != model.ErrorClassClient && l.Summary.ByClass.Server.Kinds > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(CodeErrorsCalm, nil))
	}
	if cl := l.Summary.ByClass.Client; class != model.ErrorClassServer && cl.Kinds > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(CodeErrorsClient, map[string]any{"kinds": cl.Kinds, "occurrences": cl.Occurrences}))
	}
	if l.Summary.TopService != "" && l.Summary.Occurrences > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(CodeErrorsTop, map[string]any{
			"service": l.Summary.TopService, "pct": l.Summary.TopServicePct,
		}))
	}
	// 按钮：新出现 / 又出现里最多的那一种同时有事件就去事件，否则去次数最多的那一种
	for _, it := range l.Items {
		if it.Class != model.ErrorClassClient && (it.State == model.ErrorStateNew || it.State == model.ErrorStateBack) && it.IncidentID != "" {
			out.Actions = append(out.Actions, model.InsightAction{Code: ActionViewIncident, Target: model.InsightTarget{Kind: "incident", Ref: it.IncidentID}})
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
		out.Actions = append(out.Actions, model.InsightAction{Code: ActionViewError, Target: model.InsightTarget{Kind: "error", Ref: top.Fingerprint}})
	}
	return out
}

// buildError 错误详情（key = 指纹）：这一回从什么时候开始、这段时间几次；没出现时说最近一次；
// 和哪个事件同时（写事件的主体，subjects 为 nil 或查不到时不写名字）、同一段时间有没有容器被终止、以前出现过几回、是不是标了已知
func buildError(ctx context.Context, src ErrorsSource, subjects IncidentSubjectSource, req Request) (*model.Insight, error) {
	if req.Key == "" {
		return nil, fmt.Errorf("%w: 缺少 key（错误的指纹）", ErrInvalidParams)
	}
	from, to := errorsWindow(req)
	d, err := src.Detail(ctx, errorgroups.DetailQuery{ClusterID: req.ClusterID, Fingerprint: req.Key, From: from, To: to})
	if errors.Is(err, model.ErrErrorGroupNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	subject := ""
	if subjects != nil && d.Group.IncidentID != "" {
		subject = subjects.IncidentSubjectName(ctx, d.Group.IncidentID)
	}
	return withSpan(errorInsight(d, subject), to.Sub(from)), nil
}

// errorInsight incidentSubject 同时的那起事件的主体；空串 = 查不到，只说「和一起事件同时」
func errorInsight(d *model.ErrorGroupDetail, incidentSubject string) *model.Insight {
	out := &model.Insight{Tone: model.ToneOK, Detail: []model.Phrase{}, Actions: []model.InsightAction{}}
	g := d.Group
	if g.Count == 0 {
		out.Headline = model.NewPhrase(CodeErrorQuiet, map[string]any{"lastAt": g.LastSeen})
	} else {
		startedAt := g.FirstSeen
		if len(d.Episodes) > 0 && d.Episodes[0].EndedAt == "" {
			startedAt = d.Episodes[0].StartedAt
		}
		out.Headline = model.NewPhrase(CodeErrorActive, map[string]any{"startedAt": startedAt, "count": g.Count})
		out.Tone = model.ToneWarn
		if g.State == model.ErrorStateNew || g.State == model.ErrorStateBack || g.State == model.ErrorStateRising {
			out.Tone = model.ToneCrit
		}
	}
	if g.IncidentID != "" {
		if incidentSubject != "" {
			out.Detail = append(out.Detail, model.NewPhrase(CodeErrorWithIncident, map[string]any{"subject": incidentSubject}))
		} else {
			out.Detail = append(out.Detail, model.NewPhrase(CodeErrorWithIncidentUnnamed, nil))
		}
		out.Actions = append(out.Actions, model.InsightAction{Code: ActionViewIncident, Target: model.InsightTarget{Kind: "incident", Ref: g.IncidentID}})
	}
	if len(d.Kills) > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(CodeErrorKills, map[string]any{"n": len(d.Kills), "firstAt": d.Kills[0].At}))
	}
	if n := len(d.Episodes); n > 1 {
		out.Detail = append(out.Detail, model.NewPhrase(CodeErrorEpisodes, map[string]any{"n": n}))
	}
	if g.Known {
		out.Detail = append(out.Detail, model.NewPhrase(CodeErrorKnown, nil))
	}
	return out
}
