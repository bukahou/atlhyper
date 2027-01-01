package chain

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

// ProbeWindow 故障链时间轴里一个域名的探测汇总；Known 为假 = 没取（取不到时调用方另记）
type ProbeWindow struct {
	Known                     bool
	Count, Failed, Unverified int64 // Unverified 有回应但不知道好不好（model.ProbeStateUnverified），不在 Failed 里
}

// probeRange 外部一行的探测按什么参数取
type probeRange struct {
	from, to time.Time
	bucket   time.Duration
}

// externalQuery 外部一行的探测按什么参数取：只取时间轴那一段（起点到最后一格的终点）；格宽是时间轴格宽的整数倍、不细于探测的最小一格，
// 格数超过探测一次能取的上限时放宽到几格并一格（点落在各自那一格上）。早于保留期时给原因码
func externalQuery(c *model.IncidentChain, now time.Time) (probeRange, string) {
	times, step, _ := axisOf(c)
	if len(times) == 0 || step <= 0 {
		return probeRange{}, model.ChainReasonNoSeries
	}
	from, to := times[0], times[len(times)-1].Add(step)
	if to.Before(now.Add(-command.TelemetryRetention)) {
		return probeRange{}, model.ChainReasonBeyondRetention
	}
	bucket := max(step, time.Duration(command.MinProbeBucket)*time.Second)
	if cells := int64(to.Sub(from) / bucket); cells > command.MaxProbeBucketCount {
		bucket *= time.Duration((cells + command.MaxProbeBucketCount - 1) / command.MaxProbeBucketCount)
	}
	return probeRange{from: from, to: to, bucket: bucket}, ""
}

// ExternalWindow 故障链时间轴里这个域名探测了几次、几次没打开（与外部一行同一次查询）
func ExternalWindow(ctx context.Context, probes ProbeSeriesReader, clusterID, host string, c *model.IncidentChain, now time.Time) (ProbeWindow, error) {
	q, reason := externalQuery(c, now)
	if reason != "" {
		return ProbeWindow{}, nil
	}
	series, err := probes.ProbeSeriesBetween(ctx, clusterID, host, q.from, q.to, q.bucket)
	if err != nil {
		return ProbeWindow{}, err
	}
	out := ProbeWindow{Known: true}
	if series == nil {
		return out, nil
	}
	for _, p := range series.Points {
		at, err := time.Parse(time.RFC3339, p.At)
		if err != nil || at.Before(q.from) || !at.Before(q.to) {
			continue
		}
		out.Count += p.Count
		out.Failed += p.Failed
		out.Unverified += p.Unverified
	}
	return out, nil
}

// ExternalSections 外部一环的四节：最近几次（第一条是时间轴里的汇总）、域名解析、证书、最近一次的耗时分段。
// 读不到这个域名的结果时只有一节，写查询出错
func ExternalSections(ev *model.ProbeHostEvidence, err error, win ProbeWindow) []model.EvidenceSection {
	attempts := list(phrases.CodeEvidenceProbeAttempts)
	if err != nil || ev == nil {
		return []model.EvidenceSection{withItem(attempts, model.ToneWarn, phrases.CodeEvidenceQueryFailed, nil)}
	}
	if win.Known && win.Count > 0 {
		tone := model.ToneOK
		if win.Failed > 0 {
			tone = model.ToneCrit
		}
		code, params := phrases.CodeEvidenceProbeWindow, map[string]any{"count": win.Count, "failed": win.Failed}
		if win.Unverified > 0 {
			code, params["unverified"] = phrases.CodeEvidenceProbeWindowUnverified, win.Unverified
		}
		attempts = withItem(attempts, tone, code, params)
	}
	dnsFailed := 0
	for _, a := range ev.Attempts {
		code, params, tone := phrases.CodeEvidenceProbeOK, map[string]any{"status": a.StatusCode}, model.ToneOK
		switch {
		case a.ErrorType != "":
			code, params, tone = phrases.CodeEvidenceProbeError, map[string]any{"errorType": a.ErrorType}, model.ToneCrit
		case a.Unverified:
			code, params = phrases.CodeEvidenceProbeUnverified, map[string]any{"status": a.StatusCode, "path": a.Path}
		case !a.OK:
			code, tone = phrases.CodeEvidenceProbeBadStatus, model.ToneCrit
		}
		if a.ErrorType == probe.ErrorDNS {
			dnsFailed++
		}
		sub := model.NewPhrase(phrases.CodeEvidenceAt, map[string]any{"at": a.At})
		attempts.Items = append(attempts.Items, model.EvidenceItem{Tone: tone, Text: model.NewPhrase(code, params), Sub: &sub})
	}
	if len(attempts.Items) == 0 {
		attempts = withItem(attempts, model.ToneOK, phrases.CodeEvidenceNoData, nil)
	}

	dns := list(phrases.CodeEvidenceProbeDNS)
	switch {
	case dnsFailed > 0:
		dns = withItem(dns, model.ToneCrit, phrases.CodeEvidenceDNSFailed, map[string]any{"count": dnsFailed, "total": len(ev.Attempts)})
	case ev.Last != nil:
		dns = withItem(dns, model.ToneOK, phrases.CodeEvidenceDNSOK, map[string]any{"dnsMs": ev.Last.PhasesMs.DNS})
	default:
		dns = withItem(dns, model.ToneOK, phrases.CodeEvidenceNoData, nil)
	}

	cert := list(phrases.CodeEvidenceCert)
	if c := ev.Cert; c != nil {
		tone := model.ToneOK
		if c.Expiring {
			tone = model.ToneWarn
		}
		item := model.EvidenceItem{Tone: tone, Text: model.NewPhrase(phrases.CodeEvidenceCertDays, map[string]any{"days": c.DaysLeft, "notAfterAt": c.NotAfter})}
		if c.Renewing {
			sub := model.NewPhrase(phrases.CodeEvidenceCertRenewing, nil)
			item.Sub = &sub
		}
		cert.Items = append(cert.Items, item)
	} else if ev.Last != nil && ev.Last.Scheme == probe.SchemeHTTP {
		cert = withItem(cert, model.ToneOK, phrases.CodeEvidenceCertPlainHTTP, nil)
	} else {
		cert = withItem(cert, model.ToneOK, phrases.CodeEvidenceCertNone, nil)
	}

	phases := kv(phrases.CodeEvidenceProbePhases)
	if l := ev.Last; l != nil {
		for _, r := range []struct {
			code string
			v    float64
		}{{phrases.CodeKVPhaseDNS, l.PhasesMs.DNS}, {phrases.CodeKVPhaseConnect, l.PhasesMs.Connect}, {phrases.CodeKVPhaseTLS, l.PhasesMs.TLS}, {phrases.CodeKVPhaseTTFB, l.PhasesMs.TTFB}, {phrases.CodeKVPhaseTotal, l.TotalMs}} {
			phases.Rows = append(phases.Rows, numRow(r.code, nil, r.v, "ms", model.ToneOK))
		}
	} else {
		phases = withItem(asList(phases), model.ToneOK, phrases.CodeEvidenceNoData, nil)
	}
	return []model.EvidenceSection{attempts, dns, cert, phases}
}

// ExternalWhy 外部一环的「为什么」：有起点（时间轴里第一格失败）时与其它环同一套规则；
// 时间轴里一直打得开 → 排除外部；有回应但不知道好不好 → 只能排除「连不上」；没有探测结果 → 判断不了
func ExternalWhy(lane *model.ChainLane, win ProbeWindow) *model.EvidenceWhy {
	if lane.OnsetIndex != nil {
		return whyOf(lane, nil)
	}
	if win.Known && win.Failed == 0 && win.Unverified > 0 {
		return &model.EvidenceWhy{Tone: model.ToneOK, Phrase: model.NewPhrase(phrases.CodeWhyExternalUnverified, map[string]any{"count": win.Unverified}), Source: "rules"}
	}
	if win.Known && win.Count > 0 && win.Failed == 0 {
		return &model.EvidenceWhy{Tone: model.ToneOK, Phrase: model.NewPhrase(phrases.CodeWhyExternalOK, map[string]any{"count": win.Count}), Source: "rules"}
	}
	return &model.EvidenceWhy{Tone: model.ToneOK, Phrase: model.NewPhrase(phrases.CodeWhyExternalNone, nil), Source: "rules"}
}
