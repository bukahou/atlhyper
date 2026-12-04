package chain

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

// ProbeWindow 故障链时间轴里一个域名的探测汇总；Known 为假 = 没取（取不到时调用方另记）
type ProbeWindow struct {
	Known         bool
	Count, Failed int64
}

// externalQuery 外部一行的探测按什么参数取：不细于探测的最小一格，从时间轴起点取到现在，取整到格（同一时段的查询共用缓存）。
// 超出探测能取的范围时 ok 为假
func externalQuery(from time.Time, step time.Duration, now time.Time) (since, bucket time.Duration, ok bool) {
	bucket = max(step, time.Duration(command.MinProbeBucket)*time.Second)
	since = (now.Sub(from)/bucket + 2) * bucket // 多取一格让起点那一格不缺
	if since > command.MaxProbeSince || int64(since/bucket) > command.MaxProbeBucketCount {
		return 0, 0, false
	}
	return since, bucket, true
}

// ExternalWindow 故障链时间轴里这个域名探测了几次、几次没打开（与外部一行同一次查询）
func ExternalWindow(ctx context.Context, probes ProbeSeriesReader, clusterID, host string, c *model.IncidentChain, now time.Time) (ProbeWindow, error) {
	from, err := time.Parse(time.RFC3339, c.Window.From)
	if err != nil {
		return ProbeWindow{}, err
	}
	to, err := time.Parse(time.RFC3339, c.Window.To)
	if err != nil {
		return ProbeWindow{}, err
	}
	step := time.Duration(c.Window.StepSeconds) * time.Second
	since, bucket, ok := externalQuery(from, step, now)
	if !ok {
		return ProbeWindow{}, nil
	}
	series, err := probes.ProbeSeriesSince(ctx, clusterID, host, since, bucket)
	if err != nil {
		return ProbeWindow{}, err
	}
	out := ProbeWindow{Known: true}
	if series == nil {
		return out, nil
	}
	end := to.Add(step)
	for _, p := range series.Points {
		at, err := time.Parse(time.RFC3339, p.At)
		if err != nil || at.Before(from) || !at.Before(end) {
			continue
		}
		out.Count += p.Count
		out.Failed += p.Failed
	}
	return out, nil
}

// ExternalSections 外部一环的四节：最近几次（第一条是时间轴里的汇总）、域名解析、证书、最近一次的耗时分段。
// 读不到这个域名的结果时只有一节，写查询出错
func ExternalSections(ev *model.ProbeHostEvidence, err error, win ProbeWindow) []model.EvidenceSection {
	attempts := list(insight.CodeEvidenceProbeAttempts)
	if err != nil || ev == nil {
		return []model.EvidenceSection{withItem(attempts, model.ToneWarn, insight.CodeEvidenceQueryFailed, nil)}
	}
	if win.Known && win.Count > 0 {
		tone := model.ToneOK
		if win.Failed > 0 {
			tone = model.ToneCrit
		}
		attempts = withItem(attempts, tone, insight.CodeEvidenceProbeWindow, map[string]any{"count": win.Count, "failed": win.Failed})
	}
	dnsFailed := 0
	for _, a := range ev.Attempts {
		code, params, tone := insight.CodeEvidenceProbeOK, map[string]any{"status": a.StatusCode}, model.ToneOK
		switch {
		case a.ErrorType != "":
			code, params, tone = insight.CodeEvidenceProbeError, map[string]any{"errorType": a.ErrorType}, model.ToneCrit
		case !a.OK:
			code, tone = insight.CodeEvidenceProbeBadStatus, model.ToneCrit
		}
		if a.ErrorType == probe.ErrorDNS {
			dnsFailed++
		}
		sub := model.NewPhrase(insight.CodeEvidenceAt, map[string]any{"at": a.At})
		attempts.Items = append(attempts.Items, model.EvidenceItem{Tone: tone, Text: model.NewPhrase(code, params), Sub: &sub})
	}
	if len(attempts.Items) == 0 {
		attempts = withItem(attempts, model.ToneOK, insight.CodeEvidenceNoData, nil)
	}

	dns := list(insight.CodeEvidenceProbeDNS)
	switch {
	case dnsFailed > 0:
		dns = withItem(dns, model.ToneCrit, insight.CodeEvidenceDNSFailed, map[string]any{"count": dnsFailed, "total": len(ev.Attempts)})
	case ev.Last != nil:
		dns = withItem(dns, model.ToneOK, insight.CodeEvidenceDNSOK, map[string]any{"dnsMs": ev.Last.PhasesMs.DNS})
	default:
		dns = withItem(dns, model.ToneOK, insight.CodeEvidenceNoData, nil)
	}

	cert := list(insight.CodeEvidenceCert)
	if c := ev.Cert; c != nil {
		tone := model.ToneOK
		if c.Expiring {
			tone = model.ToneWarn
		}
		item := model.EvidenceItem{Tone: tone, Text: model.NewPhrase(insight.CodeEvidenceCertDays, map[string]any{"days": c.DaysLeft, "notAfterAt": c.NotAfter})}
		if c.Renewing {
			sub := model.NewPhrase(insight.CodeEvidenceCertRenewing, nil)
			item.Sub = &sub
		}
		cert.Items = append(cert.Items, item)
	} else {
		cert = withItem(cert, model.ToneOK, insight.CodeEvidenceCertNone, nil)
	}

	phases := kv(insight.CodeEvidenceProbePhases)
	if l := ev.Last; l != nil {
		for _, r := range []struct {
			code string
			v    float64
		}{{insight.CodeKVPhaseDNS, l.PhasesMs.DNS}, {insight.CodeKVPhaseConnect, l.PhasesMs.Connect}, {insight.CodeKVPhaseTLS, l.PhasesMs.TLS}, {insight.CodeKVPhaseTTFB, l.PhasesMs.TTFB}, {insight.CodeKVPhaseTotal, l.TotalMs}} {
			phases.Rows = append(phases.Rows, numRow(r.code, nil, r.v, "ms", model.ToneOK))
		}
	} else {
		phases = withItem(asList(phases), model.ToneOK, insight.CodeEvidenceNoData, nil)
	}
	return []model.EvidenceSection{attempts, dns, cert, phases}
}

// ExternalWhy 外部一环的「为什么」：有起点（时间轴里第一格失败）时与其它环同一套规则；
// 时间轴里一直打得开 → 排除外部；没有探测结果 → 判断不了
func ExternalWhy(lane *model.ChainLane, win ProbeWindow) *model.EvidenceWhy {
	if lane.OnsetIndex != nil {
		return whyOf(lane, nil)
	}
	if win.Known && win.Count > 0 && win.Failed == 0 {
		return &model.EvidenceWhy{Tone: model.ToneOK, Phrase: model.NewPhrase(insight.CodeWhyExternalOK, map[string]any{"count": win.Count}), Source: "rules"}
	}
	return &model.EvidenceWhy{Tone: model.ToneOK, Phrase: model.NewPhrase(insight.CodeWhyExternalNone, nil), Source: "rules"}
}
