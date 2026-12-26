package insight

import (
	"context"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
)

// vsUsualMin P99 到平时的这么多倍以上才说「是平时的几倍」（引擎判出异常是前提）
const vsUsualMin = 1.5

// buildService 服务详情：是它自己慢还是被下游拖累、比平时慢几倍，时间花在哪个下游上，自己的 CPU 与内存，Pod 有没有没就绪的；
// 没有链路数据、这段时间没有请求、要先选环境时只说这一点与 Pod；最近一次发布之后变差了、还没好的（与服务清单同一份）不说正常；
// key = namespace/name
func buildService(ctx context.Context, src ServicesSource, req Request) (*model.Insight, error) {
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
	return withSpan(serviceInsight(d), windowSpan(req, req.APM != nil, apm.SnapshotWindow)), nil
}

// releasePhrases 发布之后变差了、还没好的说法（错误在前、变慢在后）；没有变差、已经好了的为空。服务详情与总览「值得看一眼」共用
func releasePhrases(o *model.ReleaseOutcome) (out []model.Phrase) {
	if o == nil || o.State != model.ReleaseStillWorse {
		return nil
	}
	for _, m := range o.Worse {
		usual := 0.0
		if m.Usual != nil {
			usual = *m.Usual
		}
		switch {
		case m.Kind == model.ReleaseWorseErrors:
			out = append(out, model.NewPhrase(CodeServiceReleaseErrors, map[string]any{"at": o.At, "afterPct": m.After, "usualPct": usual}))
		case m.Before == nil:
			out = append(out, model.NewPhrase(CodeServiceReleaseSlowerUsual, map[string]any{"at": o.At, "afterMs": m.After, "usualMs": usual}))
		default:
			metric := map[string]string{"p95Ms": "P95", "p99Ms": "P99"}[m.Metric]
			out = append(out, model.NewPhrase(CodeServiceReleaseSlower, map[string]any{"at": o.At, "minutes": m.Minutes, "metric": metric, "beforeMs": *m.Before, "afterMs": m.After}))
		}
	}
	return out
}

// releaseNote 发布不影响现在这句结论时补的一句：刚发布还在看、变差过已经好了或看不出好没好、没查到；都不是时没有
func releaseNote(o *model.ReleaseOutcome) (model.Phrase, bool) {
	if o == nil {
		return model.Phrase{}, false
	}
	switch o.State {
	case model.ReleaseWatching:
		return model.NewPhrase(CodeServiceReleaseWatching, map[string]any{"at": o.At, "minutes": o.Minutes}), true
	case model.ReleaseRecovered:
		return model.NewPhrase(CodeServiceReleaseRecovered, map[string]any{"at": o.At}), true
	case model.ReleaseUnclear:
		return model.NewPhrase(CodeServiceReleaseUnclear, map[string]any{"at": o.At}), true
	case model.ReleaseUnread:
		return model.NewPhrase(CodeServiceReleaseUnread, nil), true
	}
	return model.Phrase{}, false
}

func serviceInsight(d *model.ServiceDetailView) *model.Insight {
	st := d.Service.Status
	out := &model.Insight{Tone: st.Tone}
	if d.Service.IncidentID != "" {
		out.Actions = append(out.Actions, model.InsightAction{Code: ActionViewIncident, Target: model.InsightTarget{Kind: "incident", Ref: d.Service.IncidentID}})
	}
	worse := releasePhrases(d.Release)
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
	if p, ok := releaseNote(d.Release); ok {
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
