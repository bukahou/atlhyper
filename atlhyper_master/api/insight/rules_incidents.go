package insight

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

// IncidentsSource 事件页的数据：就是事件页自己显示的汇总
type IncidentsSource interface {
	GetIncidentsOverview(ctx context.Context, clusterID string, loc *time.Location, now time.Time) (*model.IncidentsOverview, error)
}

// buildIncidents 事件页：有进行中的说几起、最早的是谁；没有时说最近 7 天几起与平均恢复时间；30 天内反复出事（≥ 2 次）的主体提一句
func buildIncidents(ctx context.Context, src IncidentsSource, req Request) (*model.Insight, error) {
	loc := req.Loc
	if loc == nil {
		loc = time.UTC
	}
	o, err := src.GetIncidentsOverview(ctx, req.ClusterID, loc, time.Now())
	if err != nil {
		return nil, err
	}
	if o == nil {
		return nil, model.ErrSnapshotNotReady
	}
	return incidentsInsight(o), nil
}

func incidentsInsight(o *model.IncidentsOverview) *model.Insight {
	out := &model.Insight{Tone: model.ToneOK}
	switch {
	case o.Active > 0 && o.ActiveFirst != nil:
		out.Tone = model.ToneCrit
		out.Headline = model.NewPhrase(phrases.CodeIncidentsActive, withSubject(map[string]any{"count": o.Active}, o.ActiveFirst.SubjectType, o.ActiveFirst.SubjectName))
		out.Detail, out.Actions = activeIncidentLines(o)
	case o.Last7d == 0 && o.WatchedSince != nil:
		out.Headline = model.NewPhrase(phrases.CodeIncidentsQuietSince, map[string]any{"at": *o.WatchedSince})
	case o.Last7d == 0:
		out.Headline = model.NewPhrase(phrases.CodeIncidentsQuietWeek, nil)
	case o.MTTR.Lost > 0:
		// 有失联关闭的：不说「都已恢复」（关闭不等于恢复，aiops.ClosedLost）
		out.Headline = model.NewPhrase(phrases.CodeIncidentsCalmLost, map[string]any{"count": o.Last7d, "lost": o.MTTR.Lost})
		out.Detail = mttrLine(o)
	case o.MTTR.NewUsual > 0:
		// 有人认作新的平时的：没有恢复
		out.Headline = model.NewPhrase(phrases.CodeIncidentsCalmNewUsual, map[string]any{"count": o.Last7d, "accepted": o.MTTR.NewUsual})
		out.Detail = mttrLine(o)
	case o.MTTR.Recovering > 0:
		// 有还在恢复观察的：风险回落了，但观察期没满，不说「都已恢复」
		out.Headline = model.NewPhrase(phrases.CodeIncidentsCalmRecovering, map[string]any{"count": o.Last7d, "recovering": o.MTTR.Recovering})
		out.Detail = mttrLine(o)
	default:
		out.Headline = model.NewPhrase(phrases.CodeIncidentsCalm, map[string]any{"count": o.Last7d})
		out.Detail = mttrLine(o)
	}
	if len(o.Recurring) > 0 && o.Recurring[0].Count >= 2 {
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeIncidentsRecurring, map[string]any{"name": o.Recurring[0].Name, "count": o.Recurring[0].Count}))
		if out.Tone == model.ToneOK {
			out.Tone = model.ToneWarn
		}
	}
	return out
}

// mttrLine 平均恢复时间那一句（只数已恢复的）；没有已恢复的为 nil
func mttrLine(o *model.IncidentsOverview) []model.Phrase {
	if o.MTTRSeconds == nil {
		return nil
	}
	return []model.Phrase{model.NewPhrase(phrases.CodeIncidentsMTTR, map[string]any{"count": o.MTTR.Closed + o.MTTR.Recovering, "mttrSeconds": *o.MTTRSeconds})}
}

// maxActiveLinks 顶上那句最多给几起进行中的事件各一个「查看」按钮
const maxActiveLinks = 5

// activeIncidentLines 进行中的每一起一个「查看」按钮（写主体名）：挂在源头下的不单独成行，列表里找不到，按钮直接去它的事件页；
// 并说一句它挂在哪一起下面、几起已回落正在确认。没有逐起名单时（旧数据）只给最早那一起
func activeIncidentLines(o *model.IncidentsOverview) ([]model.Phrase, []model.InsightAction) {
	list := o.ActiveList
	if len(list) == 0 {
		list = []model.ActiveIncidentRef{{ID: o.ActiveFirst.ID, SubjectType: o.ActiveFirst.SubjectType, SubjectName: o.ActiveFirst.SubjectName}}
	}
	var detail []model.Phrase
	var actions []model.InsightAction
	clearing := 0
	for i, inc := range list {
		if inc.Clearing {
			clearing++
		}
		if i < maxActiveLinks {
			actions = append(actions, model.InsightAction{Code: phrases.ActionViewIncident, Target: model.InsightTarget{Kind: "incident", Ref: inc.ID, Name: subjectShown(inc.SubjectType, inc.SubjectName)}})
		}
		if inc.RootIncidentID != "" && inc.RootSubjectName != "" {
			detail = append(detail, model.NewPhrase(phrases.CodeIncidentsMember, withSubject(map[string]any{"root": inc.RootSubjectName}, inc.SubjectType, inc.SubjectName)))
		}
	}
	if clearing > 0 {
		detail = append(detail, model.NewPhrase(phrases.CodeIncidentsClearing, map[string]any{"count": clearing}))
	}
	return detail, actions
}
