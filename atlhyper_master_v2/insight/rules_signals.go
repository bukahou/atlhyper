package insight

import (
	"context"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/cluster"
)

// buildLogs 日志页：最近 5 分钟有没有错误、哪个服务最多；没有错误时说一共多少条（与日志页左侧的分布同一份摘要）
func buildLogs(ctx context.Context, src ResourceSource, req Request) (*model.Insight, error) {
	snap, err := src.GetSnapshot(ctx, req.ClusterID)
	if err != nil {
		return nil, err
	}
	if snap == nil || snap.OTel == nil || snap.OTel.LogsSummary == nil {
		return nil, model.ErrSnapshotNotReady
	}
	s := snap.OTel.LogsSummary
	errs := s.SeverityCounts["ERROR"]
	if s.TotalEntries == 0 {
		return &model.Insight{Tone: model.ToneUnknown, Headline: model.NewPhrase(CodeLogsNone, nil)}, nil
	}
	if errs == 0 {
		return &model.Insight{Tone: model.ToneOK, Headline: model.NewPhrase(CodeLogsOK, map[string]any{"total": s.TotalEntries})}, nil
	}
	out := &model.Insight{Tone: model.ToneWarn, Headline: model.NewPhrase(CodeLogsErrors, map[string]any{"count": errs, "total": s.TotalEntries})}
	if len(s.ServiceErrors) > 0 {
		top := s.ServiceErrors[0] // 已按错误数从多到少
		out.Detail = append(out.Detail, model.NewPhrase(CodeLogsTopService, map[string]any{"service": top.Service, "count": top.Count}))
	}
	return out, nil
}

// buildTraces 链路页（快照的 15 分钟窗口）：这个服务的请求有没有出错、P95、时间主要花在哪；key = 服务名（空 = 请求最多的）
func buildTraces(ctx context.Context, src ResourceSource, req Request) (*model.Insight, error) {
	snap, err := src.GetSnapshot(ctx, req.ClusterID)
	if err != nil {
		return nil, err
	}
	if snap == nil {
		return nil, model.ErrSnapshotNotReady
	}
	return tracesInsight(snap, req.Key)
}

func tracesInsight(snap *cluster.ClusterSnapshot, service string) (*model.Insight, error) {
	if snap.OTel == nil {
		return &model.Insight{Tone: model.ToneUnknown, Headline: model.NewPhrase(CodeTracesNone, nil)}, nil
	}
	o := convert.TraceOverview(snap.OTel.APMServices, snap.OTel.APMTopology, service)
	if o == nil {
		return nil, ErrNotFound
	}
	if o.Service == "" || o.Requests == 0 {
		return &model.Insight{Tone: model.ToneUnknown, Headline: model.NewPhrase(CodeTracesNone, nil)}, nil
	}
	out := &model.Insight{Tone: model.ToneOK}
	if o.ErrorPct > 0 {
		out.Tone = model.ToneWarn
		out.Headline = model.NewPhrase(CodeTracesErrors, map[string]any{"service": o.Service, "total": o.Requests, "errorPct": o.ErrorPct})
	} else {
		out.Headline = model.NewPhrase(CodeTracesOK, map[string]any{"service": o.Service, "total": o.Requests, "p95Ms": o.P95Ms})
	}
	if o.Slowest != nil && o.Slowest.SharePct >= 1 {
		out.Detail = append(out.Detail, model.NewPhrase(CodeServiceTimeIn, map[string]any{"callee": o.Slowest.Name, "pct": o.Slowest.SharePct}))
	}
	return out, nil
}
