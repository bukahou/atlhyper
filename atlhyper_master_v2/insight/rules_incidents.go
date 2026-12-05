package insight

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
)

// IncidentsSource 事件页的数据：就是事件页自己显示的汇总
type IncidentsSource interface {
	GetIncidentsOverview(ctx context.Context, clusterID string, loc *time.Location, now time.Time) (*model.IncidentsOverview, error)
}

// buildIncidents 事件页：有进行中的说几起、最早的是谁；没有时说最近 7 天几起与平均恢复时间；30 天内反复出事（≥ 2 次）的主体提一句
func buildIncidents(ctx context.Context, src IncidentsSource, req Request) (*model.Insight, error) {
	o, err := src.GetIncidentsOverview(ctx, req.ClusterID, time.UTC, time.Now())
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
		out.Headline = model.NewPhrase(CodeIncidentsActive, map[string]any{"count": o.Active, "subject": o.ActiveFirst.SubjectName})
		out.Actions = append(out.Actions, model.InsightAction{Code: ActionViewIncident, Target: model.InsightTarget{Kind: "incident", Ref: o.ActiveFirst.ID}})
	case o.Last7d == 0:
		out.Headline = model.NewPhrase(CodeIncidentsQuietWeek, nil)
	default:
		out.Headline = model.NewPhrase(CodeIncidentsCalm, map[string]any{"count": o.Last7d})
		if o.MTTRSeconds != nil {
			out.Detail = append(out.Detail, model.NewPhrase(CodeIncidentsMTTR, map[string]any{"count": o.MTTR.Closed + o.MTTR.Recovering, "mttrSeconds": *o.MTTRSeconds}))
		}
	}
	if len(o.Recurring) > 0 && o.Recurring[0].Count >= 2 {
		out.Detail = append(out.Detail, model.NewPhrase(CodeIncidentsRecurring, map[string]any{"name": o.Recurring[0].Name, "count": o.Recurring[0].Count}))
		if out.Tone == model.ToneOK {
			out.Tone = model.ToneWarn
		}
	}
	return out
}
