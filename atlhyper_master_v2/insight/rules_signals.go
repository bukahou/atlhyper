package insight

import (
	"context"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/log"
)

// buildLogs 日志页：有没有错误、哪个服务最多；没有错误时说一共多少条。网关按页面的时间窗现查过时用那份条数（req.Logs），
// 否则用快照里的日志摘要（log.SummaryWindow）；句子说的那段时间随之给出（span）
func buildLogs(ctx context.Context, src ResourceSource, req Request) (*model.Insight, error) {
	snap, err := src.GetSnapshot(ctx, req.ClusterID)
	if err != nil {
		return nil, err
	}
	if w := req.Logs; w != nil {
		// 按时间窗现查的只有条数（按服务的错误数只在快照的摘要里有，不点名）
		return withSpan(logsInsight(w.Total, w.Errors, nil), windowSpan(req, true, log.SummaryWindow)), nil
	}
	if snap == nil || snap.OTel == nil || snap.OTel.LogsSummary == nil {
		return nil, model.ErrSnapshotNotReady
	}
	s := snap.OTel.LogsSummary
	return withSpan(logsInsight(s.TotalEntries, s.SeverityCounts["ERROR"], s.ServiceErrors), log.SummaryWindow), nil
}

// logsInsight 这段时间有没有错误、哪个服务最多（topErrors 为空时不点名）
func logsInsight(total, errs int64, topErrors []log.ServiceErrorCount) *model.Insight {
	if total == 0 {
		return &model.Insight{Tone: model.ToneUnknown, Headline: model.NewPhrase(CodeLogsNone, nil)}
	}
	if errs == 0 {
		return &model.Insight{Tone: model.ToneOK, Headline: model.NewPhrase(CodeLogsOK, map[string]any{"total": total})}
	}
	out := &model.Insight{Tone: model.ToneWarn, Headline: model.NewPhrase(CodeLogsErrors, map[string]any{"count": errs, "total": total})}
	if top, ok := topErrorService(topErrors); ok {
		out.Detail = append(out.Detail, model.NewPhrase(CodeLogsTopService, map[string]any{"service": top.Service, "count": top.Count}))
	}
	return out
}

// topErrorService 错误最多的服务：摘要按（命名空间，服务名，环境）分行，句子不分环境（与前一句同一组条件 = 全部环境），
// 所以同一（命名空间，服务名）的几个环境先加起来再比；同数时取摘要里排在前的
func topErrorService(rows []log.ServiceErrorCount) (log.ServiceErrorCount, bool) {
	type key struct{ ns, name string }
	sums := map[key]int64{}
	var order []key
	for _, r := range rows {
		k := key{r.Namespace, r.Service}
		if _, seen := sums[k]; !seen {
			order = append(order, k)
		}
		sums[k] += r.Count
	}
	var best log.ServiceErrorCount
	for _, k := range order {
		if n := sums[k]; n > best.Count {
			best = log.ServiceErrorCount{Namespace: k.ns, Service: k.name, Count: n}
		}
	}
	return best, best.Count > 0
}

// buildTraces 链路页（网关按页面的时间窗现查过时用 req.APM，否则用快照的 apm.SnapshotWindow）：这个服务的请求有没有出错、P95、
// 时间主要花在哪；key = 服务名（空 = 请求最多的）
func buildTraces(ctx context.Context, src ResourceSource, req Request) (*model.Insight, error) {
	snap, err := src.GetSnapshot(ctx, req.ClusterID)
	if err != nil {
		return nil, err
	}
	if snap == nil || req.APM == nil && snap.OTel.Unread(cluster.OTelSignalAPMServices) {
		return nil, model.ErrSnapshotNotReady
	}
	out, err := tracesInsight(req.APM.Apply(snap), req.Key, apm.ServiceScope{Env: req.Env, EnvGroup: req.EnvGroup})
	if err != nil {
		return nil, err
	}
	return withSpan(out, windowSpan(req, req.APM != nil, apm.SnapshotWindow)), nil
}

func tracesInsight(snap *cluster.ClusterSnapshot, service string, scope apm.ServiceScope) (*model.Insight, error) {
	if snap.OTel == nil {
		return &model.Insight{Tone: model.ToneUnknown, Headline: model.NewPhrase(CodeTracesNone, nil)}, nil
	}
	o := convert.TraceOverview(snap, snap.OTel.APMServices, snap.OTel.APMTopology, service, scope)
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
	if o.Slowest != nil {
		if p, ok := timeInPhrase(o.Slowest.Name, o.Slowest.SharePct); ok {
			out.Detail = append(out.Detail, p)
		}
	}
	return out, nil
}
