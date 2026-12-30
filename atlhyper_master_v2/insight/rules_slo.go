package insight

import (
	"context"
	"fmt"
	"math"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/logger"
	slomodel "AtlHyper/model_v3/slo"
)

var sloLog = logger.Module("SLOInsight")

// SLOSource SLO 页的数据：就是 SLO 页自己显示的入口列表，加上入口转给哪些后端服务的路由对应（service.Query 满足）
type SLOSource interface {
	GetSLODomains(ctx context.Context, clusterID, timeRange, envGroup string) (*model.SLODomainsResponseV2, error)
	GetSLORouteMappingsByDomain(ctx context.Context, clusterID, domain string) ([]*model.SLORouteMapping, error)
	// ServicePageRef 服务页认的名字（namespace/name）：路由写的 K8s Service 与链路里的服务按对应规则是同一个时给链路名
	ServicePageRef(ctx context.Context, clusterID, ref string) string
}

// ProbeListSource SLO 页「从外面看」的探测列表（probes.Probes 满足）：证书快到期那句取它，与页面同一份、同一个缓存
type ProbeListSource interface {
	List(ctx context.Context, clusterID string) (*model.ProbeList, error)
}

// buildSLO SLO 页：有没达标的说几个、最差的是谁；都达标时说一共几个（都按各入口的目标窗口，句子里带上窗口）；
// 补一句错误预算剩得最少的入口（已经用完时说用完了、一共几个，不说负数）、按现在的速度最先用完预算的入口、P95 最慢的入口，和证书快到期的入口。
// 探测列表取不到时证书那句不出（记日志），其余照说
func buildSLO(ctx context.Context, src SLOSource, probes ProbeListSource, req Request) (*model.Insight, error) {
	window, err := sloWindowOf(req)
	if err != nil {
		return nil, err
	}
	resp, err := src.GetSLODomains(ctx, req.ClusterID, window, req.EnvGroup)
	if err != nil {
		return nil, err
	}
	var list *model.ProbeList
	if probes != nil {
		if list, err = probes.List(ctx, req.ClusterID); err != nil {
			sloLog.Warn("读探测列表失败，结论里不说证书", "cluster", req.ClusterID, "err", err)
			list = nil
		}
	}
	return sloInsight(resp, list), nil
}

func sloInsight(resp *model.SLODomainsResponseV2, probes *model.ProbeList) *model.Insight {
	out := &model.Insight{Tone: model.ToneOK, Detail: []model.Phrase{}, Actions: []model.InsightAction{}}
	sum := resp.Summary
	if len(resp.Domains) == 0 {
		out.Headline = model.NewPhrase(CodeSLONone, nil)
		return out
	}
	// 达标与否按各入口的目标窗口（与查看窗口无关），句子里带上是哪个窗口
	span := TargetSpanParam(sum.WindowDays)
	worst := worstDomain(resp.Domains)
	notCollectedSaid, tooEarlySaid := false, false
	switch {
	case sum.CriticalCount > 0:
		out.Tone = model.ToneCrit
		out.Headline = model.NewPhrase(CodeSLOBreaching, map[string]any{"count": sum.CriticalCount, "total": len(resp.Domains), "host": worst, ParamSpan: span})
	case sum.WarningCount > 0:
		out.Tone = model.ToneWarn
		out.Headline = model.NewPhrase(CodeSLOAtRisk, map[string]any{"count": sum.WarningCount, "total": len(resp.Domains), "host": worst, ParamSpan: span})
	case sum.Judged == 0 && sum.TooEarly > 0:
		out.Tone = model.ToneUnknown
		out.Headline = tooEarlyPhrase(sum)
		tooEarlySaid = true
	case sum.Judged == 0 && sum.NoData == 0:
		// 一个入口的目标窗口都没读到
		out.Tone = model.ToneUnknown
		out.Headline = model.NewPhrase(CodeSLONotCollected, map[string]any{"count": sum.NotCollected})
		notCollectedSaid = true
	case sum.Judged == 0:
		out.Tone = model.ToneUnknown
		out.Headline = model.NewPhrase(CodeSLONoTraffic, map[string]any{"total": sum.NoData, ParamSpan: span})
	default:
		out.Headline = model.NewPhrase(CodeSLOOK, map[string]any{"total": sum.Judged, ParamSpan: span})
	}
	if sum.TooEarly > 0 && !tooEarlySaid {
		out.Detail = append(out.Detail, tooEarlyPhrase(sum))
	}
	if sum.DataSpanSeconds != nil && !tooEarlySaid {
		out.Detail = append(out.Detail, partialPhrase(*sum.DataSpanSeconds, span))
	}
	if sum.NoData > 0 && sum.Judged > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(CodeSLOQuietDomains, map[string]any{"count": sum.NoData, ParamSpan: span}))
	}
	if sum.NotCollected > 0 && !notCollectedSaid {
		out.Detail = append(out.Detail, model.NewPhrase(CodeSLONotCollected, map[string]any{"count": sum.NotCollected}))
	}
	if t := sum.TightestBudget; t != nil {
		if t.Value <= 0 {
			out.Detail = append(out.Detail, model.NewPhrase(CodeSLOBudgetExhausted, map[string]any{"host": t.Host, "count": exhaustedCount(resp.Domains)}))
		} else {
			out.Detail = append(out.Detail, model.NewPhrase(CodeSLOTightest, map[string]any{"host": t.Host, "pct": t.Value}))
		}
		if out.Tone != model.ToneOK {
			out.Actions = append(out.Actions, model.InsightAction{Code: ActionViewSLO, Target: model.InsightTarget{Kind: "domain", Ref: worst}})
		}
	}
	if host, hours, ok := soonestExhaust(resp.Domains); ok {
		out.Detail = append(out.Detail, model.NewPhrase(CodeSLOExhaust, map[string]any{"host": host, "exhaustSeconds": math.Round(hours * 3600)}))
	}
	if s := sum.Slowest; s != nil {
		out.Detail = append(out.Detail, model.NewPhrase(CodeSLOSlowest, map[string]any{"host": s.Host, "p95Ms": s.Value}))
	}
	if p, ok := certExpiring(probes); ok {
		out.Detail = append(out.Detail, p)
	}
	return out
}

func tooEarlyPhrase(sum model.SLOSummary) model.Phrase {
	params := map[string]any{"count": sum.TooEarly, "dataSeconds": int64(0)}
	if sum.DataSpanSeconds != nil {
		params["dataSeconds"] = *sum.DataSpanSeconds
	}
	return model.NewPhrase(CodeSLOTooEarly, params)
}

func partialPhrase(seconds int64, span any) model.Phrase {
	return model.NewPhrase(CodeSLOPartialData, map[string]any{"dataSeconds": seconds, ParamSpan: span})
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

// exhaustedCount 错误预算已经用完（剩余 ≤ 0，超支时是负数）的入口个数（没有预算的不算）
func exhaustedCount(domains []model.DomainSLOResponseV2) int {
	n := 0
	for _, d := range domains {
		if d.ErrorBudgetRemaining != nil && *d.ErrorBudgetRemaining <= 0 {
			n++
		}
	}
	return n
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

// certExpiring 探测判出证书快到期的入口（与探测页「证书快到期」同一个判断）：几个、最早到期的那个
func certExpiring(probes *model.ProbeList) (model.Phrase, bool) {
	if probes == nil {
		return model.Phrase{}, false
	}
	count := 0
	var first *model.ProbeItem
	for i := range probes.Items {
		it := &probes.Items[i]
		if it.Cert == nil || !it.Cert.Expiring {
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
	return model.NewPhrase(CodeSLOCertExpiring, map[string]any{"host": first.Host, "daysLeft": first.Cert.DaysLeft, "count": count}), true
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

// sloWindowOf SLO 结论的统计窗口：与页面相同（页面按顶栏的时间范围取）；不给时用默认窗口
func sloWindowOf(req Request) (string, error) {
	window := req.Window
	if window == "" {
		window = slomodel.DefaultWindow
	}
	if err := slomodel.CheckWindow(window); err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidParams, err)
	}
	return window, nil
}
