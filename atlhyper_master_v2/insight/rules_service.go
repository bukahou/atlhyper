package insight

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/apm"
)

var serviceLog = logger.Module("ServiceInsight")

// ReleaseSource 服务最近一次发布变没变坏（releasecompare.Comparer 满足，与发布卡片同一份数）
type ReleaseSource interface {
	LatestRelease(ctx context.Context, clusterID, namespace, name string, from, to time.Time) (*model.LatestRelease, error)
}

// vsUsualMin P99 到平时的这么多倍以上才说「是平时的几倍」（引擎判出异常是前提）
const vsUsualMin = 1.5

// buildService 服务详情：是它自己慢还是被下游拖累、比平时慢几倍，时间花在哪个下游上，自己的 CPU 与内存，Pod 有没有没就绪的；
// 没有链路数据、这段时间没有请求、要先选环境时只说这一点与 Pod；最近一次发布之后变坏了的（与页面发布卡片同一个判断）不说正常；
// key = namespace/name
func buildService(ctx context.Context, src ServicesSource, releases ReleaseSource, req Request) (*model.Insight, error) {
	k, ok := parseResourceKey("service:" + req.Key)
	if !ok || k.namespace == "" {
		return nil, ErrNotFound
	}
	d, err := src.GetServiceDetail(ctx, req.ClusterID, k.namespace, k.name, req.APM, req.Env)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, ErrNotFound
	}
	return withSpan(serviceInsight(d, latestRelease(ctx, releases, req, d)), windowSpan(req, req.APM != nil, apm.SnapshotWindow)), nil
}

// latestRelease 页面这段时间里最近一次发布；没有请求可说的服务不查；读失败当作没查到（结论里写出来）
func latestRelease(ctx context.Context, releases ReleaseSource, req Request, d *model.ServiceDetailView) *model.LatestRelease {
	if releases == nil || !d.Service.Traced || d.EnvironmentRequired {
		return nil
	}
	rel, err := releases.LatestRelease(ctx, req.ClusterID, d.Service.Namespace, d.Service.Name, req.From, req.To)
	if err != nil {
		serviceLog.Warn("读服务最近一次发布失败，结论里写没查到", "cluster", req.ClusterID, "service", d.Service.Namespace+"/"+d.Service.Name, "err", err)
		return &model.LatestRelease{ServiceRelease: model.ServiceRelease{Compare: &model.ReleaseCompare{Status: model.ReleaseCompareFailed}}}
	}
	return rel
}

// releasePhrases 最近一次发布之后变坏了的说法（错误在前、变慢在后）；没变坏、已经回到平时范围的为空
func releasePhrases(rel *model.LatestRelease) (out []model.Phrase) {
	if rel == nil || rel.Compare == nil || rel.Compare.Verdict == nil || rel.Compare.Verdict.Status != model.ReleaseVerdictWorse || rel.Now == model.ReleaseRecovered {
		return nil
	}
	before, after := rel.Compare.Before, rel.Compare.After
	for _, m := range rel.Compare.Verdict.Metrics {
		switch {
		case !m.Worse:
		case m.Metric == "errorPct":
			out = append(out, model.NewPhrase(CodeServiceReleaseErrors, map[string]any{"at": rel.At, "afterPct": m.After, "usualPct": m.High}))
		case before == nil || after == nil || before.Requests == 0:
			out = append(out, model.NewPhrase(CodeServiceReleaseSlowerUsual, map[string]any{"at": rel.At, "afterMs": m.After, "usualMs": m.High}))
		case after.P95Ms > before.P95Ms:
			out = append(out, model.NewPhrase(CodeServiceReleaseSlower, map[string]any{"at": rel.At, "minutes": windowMinutes(before), "metric": "P95", "beforeMs": before.P95Ms, "afterMs": after.P95Ms}))
		default:
			out = append(out, model.NewPhrase(CodeServiceReleaseSlower, map[string]any{"at": rel.At, "minutes": windowMinutes(before), "metric": "P99", "beforeMs": before.P99Ms, "afterMs": after.P99Ms}))
		}
	}
	return out
}

// windowMinutes 比的那一段有几分钟
func windowMinutes(w *model.ReleaseWindow) int {
	from, err1 := time.Parse(time.RFC3339, w.From)
	to, err2 := time.Parse(time.RFC3339, w.To)
	if err1 != nil || err2 != nil {
		return 0
	}
	return int(to.Sub(from) / time.Minute)
}

// releaseNote 发布不影响现在这句结论时补的一句：变坏过、现在回来了，或这次没查到；都不是时没有
func releaseNote(rel *model.LatestRelease) (model.Phrase, bool) {
	switch {
	case rel == nil || rel.Compare == nil:
		return model.Phrase{}, false
	case rel.Compare.Status == model.ReleaseCompareFailed:
		return model.NewPhrase(CodeServiceReleaseUnread, nil), true
	case rel.Now == model.ReleaseRecovered:
		return model.NewPhrase(CodeServiceReleaseRecovered, map[string]any{"at": rel.At}), true
	}
	return model.Phrase{}, false
}

func serviceInsight(d *model.ServiceDetailView, rel *model.LatestRelease) *model.Insight {
	st := d.Service.Status
	out := &model.Insight{Tone: st.Tone}
	if d.Service.IncidentID != "" {
		out.Actions = append(out.Actions, model.InsightAction{Code: ActionViewIncident, Target: model.InsightTarget{Kind: "incident", Ref: d.Service.IncidentID}})
	}
	worse := releasePhrases(rel)
	switch {
	case d.EnvironmentRequired:
		out.Headline = model.NewPhrase(CodeServiceEnvRequired, map[string]any{"count": len(d.Environments)})
	case !d.Service.Traced && d.SeenInTraces:
		out.Headline = model.NewPhrase(CodeServiceNoRequests, nil)
	case !d.Service.Traced:
		out.Headline = model.NewPhrase(CodeServiceUntraced, nil)
	case st.Code == model.ServiceSlow:
		out.Headline = model.NewPhrase(CodeServiceSlow, map[string]any{"p95Ms": d.Service.P95Ms, "errorPct": d.Service.ErrorPct})
	case st.Code == model.ServiceOpenIncident:
		out.Headline = model.NewPhrase(CodeServiceOpenIncident, map[string]any{"p95Ms": d.Service.P95Ms, "errorPct": d.Service.ErrorPct})
	case len(worse) > 0:
		out.Headline, worse = worse[0], worse[1:]
		if out.Tone != model.ToneCrit {
			out.Tone = model.ToneWarn
		}
	case st.Code == model.ServiceAffected:
		out.Headline = model.NewPhrase(CodeServiceAffected, nil)
	case st.Code == model.ServiceOK:
		out.Headline = model.NewPhrase(CodeServiceOK, map[string]any{"p95Ms": d.Service.P95Ms})
	default:
		out.Headline = model.NewPhrase(CodeServiceUnknown, map[string]any{"p95Ms": d.Service.P95Ms})
	}
	out.Detail = append(out.Detail, worse...)
	if p, ok := releaseNote(rel); ok {
		out.Detail = append(out.Detail, p)
	}
	if p, ok := vsUsual(d.Abnormal); ok {
		out.Detail = append(out.Detail, p)
	}
	if len(d.Callees) > 0 {
		if p, ok := timeInPhrase(d.Callees[0].Name, d.Callees[0].TimeSharePct); ok {
			out.Detail = append(out.Detail, p)
		}
	}
	usage, tight := usagePhrases(d.Usage, st.Code == model.ServiceSlow || st.Code == model.ServiceAffected)
	out.Detail = append(out.Detail, usage...)
	if tight && out.Tone == model.ToneOK {
		out.Tone = model.ToneWarn
	}
	if p := d.Service.Pods; p != nil && p.Ready < p.Total {
		out.Detail = append(out.Detail, model.NewPhrase(CodeServicePodsNotReady, map[string]any{"ready": p.Ready, "total": p.Total}))
		if out.Tone == model.ToneOK {
			out.Tone = model.ToneWarn
		}
	}
	if len(d.Operations) > 0 && out.Headline.Code == CodeServiceOK {
		out.Detail = append(out.Detail, model.NewPhrase(CodeServiceSlowestOp, map[string]any{"operation": d.Operations[0].Name, "p95Ms": d.Operations[0].P95Ms}))
	}
	return out
}

// vsUsual 引擎判出 P99 异常、现在到平时的 vsUsualMin 倍以上时：现在是平时的几倍（一位小数）
func vsUsual(abnormal []model.ServiceAbnormalMetric) (model.Phrase, bool) {
	for _, m := range abnormal {
		if m.Metric != "apm_p99_latency" || m.Baseline <= 0 {
			continue
		}
		if times := m.Current / m.Baseline; times >= vsUsualMin {
			return model.NewPhrase(CodeServiceVsUsual, map[string]any{"times": round1(times), "usualMs": m.Baseline}), true
		}
	}
	return model.Phrase{}, false
}

// usagePhrases 自己的 CPU 与内存：顶着上限的总说（tight = true）；都没顶着时只在 explain（变慢或受波及，要回答「是不是它自己」）时说
func usagePhrases(u model.ServiceUsage, explain bool) (out []model.Phrase, tight bool) {
	if c := u.CPU; c != nil && c.Pct >= u.TightPct {
		out = append(out, model.NewPhrase(CodeServiceCPUTight, map[string]any{"pod": c.Pod, "pct": c.Pct}))
	}
	if m := u.Memory; m != nil && m.Pct >= u.TightPct {
		out = append(out, model.NewPhrase(CodeServiceMemoryTight, map[string]any{"pod": m.Pod, "pct": m.Pct}))
	}
	if len(out) > 0 || !explain {
		return out, len(out) > 0
	}
	switch {
	case u.CPU != nil && u.Memory != nil:
		out = append(out, model.NewPhrase(CodeServiceUsageOK, map[string]any{"cpuPct": u.CPU.Pct, "memoryPct": u.Memory.Pct}))
	case u.CPU != nil:
		out = append(out, model.NewPhrase(CodeServiceCPUOK, map[string]any{"cpuPct": u.CPU.Pct}))
	case u.Memory != nil:
		out = append(out, model.NewPhrase(CodeServiceMemoryOK, map[string]any{"memoryPct": u.Memory.Pct}))
	}
	return out, false
}
