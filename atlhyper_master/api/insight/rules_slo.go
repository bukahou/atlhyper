package insight

import (
	"context"
	"math"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	slomodel "AtlHyper/model_v3/slo"
)

// SLOSource SLO 页的数据：就是 SLO 页自己显示的那张表（service.Query 满足）
type SLOSource interface {
	GetSLOPage(ctx context.Context, clusterID, timeRange, envGroup string) (*model.SLODomainsResponseV2, error)
}

// buildSLO SLO 页最上面那一句：几个网址都达标，或几个没达标、最差的是谁（都按各入口的目标窗口，句子里带上窗口）；
// 从外面打不开的先说。表里看得到的数（谁剩得最少、谁最慢）不再说一遍，只补表里不容易看出来的：
// 数据够不够、几个没有请求、照现在的速度最先用完的是谁、证书快到期的
func buildSLO(ctx context.Context, src SLOSource, req Request) (*model.Insight, error) {
	resp, err := src.GetSLOPage(ctx, req.ClusterID, slomodel.DefaultWindow, req.EnvGroup)
	if err != nil {
		return nil, err
	}
	return sloInsight(resp), nil
}

func sloInsight(resp *model.SLODomainsResponseV2) *model.Insight {
	out := &model.Insight{Tone: model.ToneOK, Detail: []model.Phrase{}, Actions: []model.InsightAction{}}
	sum := resp.Summary
	if len(resp.Domains) == 0 {
		out.Headline = model.NewPhrase(phrases.CodeSLONone, nil)
		return out
	}
	// 达标与否按各入口的目标窗口（与查看窗口无关），句子里带上是哪个窗口
	span := TargetSpanParam(sum.WindowDays)
	notCollectedSaid, tooEarlySaid := false, false
	missed := sum.CriticalCount + sum.WarningCount
	switch {
	case missed > 0:
		out.Tone = model.ToneWarn
		if sum.CriticalCount > 0 {
			out.Tone = model.ToneCrit
		}
		out.Headline = model.NewPhrase(phrases.CodeSLOBreaching, map[string]any{"count": missed, "total": sum.Judged, "host": worstDomain(resp.Domains), ParamSpan: span})
	case sum.Judged == 0 && sum.TooEarly > 0:
		out.Tone = model.ToneUnknown
		out.Headline = tooEarlyPhrase(sum)
		tooEarlySaid = true
	case sum.Judged == 0 && sum.NoData == 0:
		// 一个入口的目标窗口都没读到
		out.Tone = model.ToneUnknown
		out.Headline = model.NewPhrase(phrases.CodeSLONotCollected, map[string]any{"count": sum.NotCollected})
		notCollectedSaid = true
	case sum.Judged == 0:
		out.Tone = model.ToneUnknown
		out.Headline = model.NewPhrase(phrases.CodeSLONoTraffic, map[string]any{"total": sum.NoData, ParamSpan: span})
	default:
		out.Headline = model.NewPhrase(phrases.CodeSLOOK, map[string]any{"total": sum.Judged, ParamSpan: span})
	}
	if p, ok := outsideDown(resp.Domains); ok {
		out.Tone = model.ToneCrit
		out.Headline, out.Detail = p, append(out.Detail, out.Headline)
	}
	if sum.TooEarly > 0 && !tooEarlySaid {
		out.Detail = append(out.Detail, tooEarlyPhrase(sum))
	}
	if sum.DataSpanSeconds != nil && !tooEarlySaid {
		out.Detail = append(out.Detail, partialPhrase(*sum.DataSpanSeconds, span))
	}
	if sum.NoData > 0 && sum.Judged > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeSLOQuietDomains, map[string]any{"count": sum.NoData, ParamSpan: span}))
	}
	if sum.NotCollected > 0 && !notCollectedSaid {
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeSLONotCollected, map[string]any{"count": sum.NotCollected}))
	}
	if host, hours, ok := soonestExhaust(resp.Domains); ok {
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeSLOExhaust, map[string]any{"host": host, "exhaustSeconds": math.Round(hours * 3600)}))
	}
	if p, ok := certExpiring(resp.Domains); ok {
		out.Detail = append(out.Detail, p)
	}
	return out
}

func tooEarlyPhrase(sum model.SLOSummary) model.Phrase {
	params := map[string]any{"count": sum.TooEarly, "dataSeconds": int64(0)}
	if sum.DataSpanSeconds != nil {
		params["dataSeconds"] = *sum.DataSpanSeconds
	}
	return model.NewPhrase(phrases.CodeSLOTooEarly, params)
}

func partialPhrase(seconds int64, span any) model.Phrase {
	return model.NewPhrase(phrases.CodeSLOPartialData, map[string]any{"dataSeconds": seconds, ParamSpan: span})
}

// SpanMixed 各入口的目标窗口不一样时 {span} 的值（页面写「各入口不同」）
const SpanMixed = "mixed"

// TargetSpanParam 汇总句说的目标窗口：各入口一样时是它的长度（秒），不一样时为 SpanMixed
func TargetSpanParam(windowDays int) any {
	if windowDays > 0 {
		return int64(time.Duration(windowDays) * 24 * time.Hour / time.Second)
	}
	return SpanMixed
}

// soonestExhaust 按现在的速度最先用完错误预算的入口（只有在烧、还有剩余的入口才有多久用完）
func soonestExhaust(domains []model.DomainSLOResponseV2) (host string, hours float64, ok bool) {
	for _, d := range domains {
		if b := d.Budget; b != nil && b.ExhaustHours != nil && (!ok || *b.ExhaustHours < hours) {
			host, hours, ok = d.Domain, *b.ExhaustHours, true
		}
	}
	return host, hours, ok
}

// outsideDown 从外面打不开的网址（与表里那一行同一个判断）：几个、排在最前的是谁
func outsideDown(domains []model.DomainSLOResponseV2) (model.Phrase, bool) {
	count, host := 0, ""
	for _, d := range domains {
		if d.Probe == nil || d.Probe.State != model.ProbeStateDown {
			continue
		}
		if count++; host == "" {
			host = d.Domain
		}
	}
	return model.NewPhrase(phrases.CodeSLOOutsideDown, map[string]any{"host": host, "count": count}), count > 0
}

// certExpiring 探测判出证书快到期的入口（与表里那一行同一个判断）：几个、最早到期的那个
func certExpiring(domains []model.DomainSLOResponseV2) (model.Phrase, bool) {
	count := 0
	var first *model.ProbeItem
	for _, d := range domains {
		it := d.Probe
		if it == nil || it.Cert == nil || !it.Cert.Expiring {
			continue
		}
		count++
		if first == nil || it.Cert.DaysLeft < first.Cert.DaysLeft {
			first = it
		}
	}
	if first == nil {
		return model.Phrase{}, false
	}
	return model.NewPhrase(phrases.CodeSLOCertExpiring, map[string]any{"host": first.Host, "daysLeft": first.Cert.DaysLeft, "count": count}), true
}

// worstDomain 状态最差的入口（critical 先于 warning，同级取剩余预算最少的；没有预算的排在有预算的后面）
func worstDomain(domains []model.DomainSLOResponseV2) string {
	rank := map[string]int{"critical": 2, "warning": 1}
	best := -1
	host := ""
	budget := math.Inf(1)
	for _, d := range domains {
		r := rank[d.Status]
		left := math.Inf(1)
		if d.ErrorBudgetRemaining != nil {
			left = *d.ErrorBudgetRemaining
		}
		if r > best || (r == best && left < budget) {
			best, host, budget = r, d.Domain, left
		}
	}
	return host
}
