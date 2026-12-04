package insight

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master_v2/model"
	slomodel "AtlHyper/model_v3/slo"
)

// SLOSource SLO 页的数据：就是 SLO 页自己显示的入口列表，加上入口转给哪些后端服务的路由对应（service.Query 满足）
type SLOSource interface {
	GetSLODomains(ctx context.Context, clusterID, timeRange string) (*model.SLODomainsResponseV2, error)
	GetSLORouteMappingsByDomain(ctx context.Context, clusterID, domain string) ([]*model.SLORouteMapping, error)
	// ServicePageRef 服务页认的名字（namespace/name）：路由写的 K8s Service 与链路里的服务按对应规则是同一个时给链路名
	ServicePageRef(ctx context.Context, clusterID, ref string) string
}

// buildSLO SLO 页（默认窗口）：有没达标的说几个、最差的是谁；都达标时说一共几个；
// 补一句错误预算剩得最少的入口，和 P95 最慢的入口
func buildSLO(ctx context.Context, src SLOSource, req Request) (*model.Insight, error) {
	window, err := sloWindowOf(req)
	if err != nil {
		return nil, err
	}
	resp, err := src.GetSLODomains(ctx, req.ClusterID, window)
	if err != nil {
		return nil, err
	}
	return sloInsight(resp), nil
}

func sloInsight(resp *model.SLODomainsResponseV2) *model.Insight {
	out := &model.Insight{Tone: model.ToneOK, Detail: []model.Phrase{}, Actions: []model.InsightAction{}}
	sum := resp.Summary
	if len(resp.Domains) == 0 {
		out.Headline = model.NewPhrase(CodeSLONone, nil)
		return out
	}
	worst := worstDomain(resp.Domains)
	switch {
	case sum.CriticalCount > 0:
		out.Tone = model.ToneCrit
		out.Headline = model.NewPhrase(CodeSLOBreaching, map[string]any{"count": sum.CriticalCount, "total": len(resp.Domains), "host": worst})
	case sum.WarningCount > 0:
		out.Tone = model.ToneWarn
		out.Headline = model.NewPhrase(CodeSLOAtRisk, map[string]any{"count": sum.WarningCount, "total": len(resp.Domains), "host": worst})
	case sum.NoData >= len(resp.Domains):
		out.Tone = model.ToneUnknown
		out.Headline = model.NewPhrase(CodeSLONoTraffic, map[string]any{"total": len(resp.Domains)})
	default:
		out.Headline = model.NewPhrase(CodeSLOOK, map[string]any{"total": len(resp.Domains) - sum.NoData})
	}
	if sum.NoData > 0 && sum.NoData < len(resp.Domains) {
		out.Detail = append(out.Detail, model.NewPhrase(CodeSLOQuietDomains, map[string]any{"count": sum.NoData}))
	}
	if t := sum.TightestBudget; t != nil {
		out.Detail = append(out.Detail, model.NewPhrase(CodeSLOTightest, map[string]any{"host": t.Host, "pct": t.Value}))
		if out.Tone != model.ToneOK {
			out.Actions = append(out.Actions, model.InsightAction{Code: ActionViewSLO, Target: model.InsightTarget{Kind: "domain", Ref: worst}})
		}
	}
	if s := sum.Slowest; s != nil {
		out.Detail = append(out.Detail, model.NewPhrase(CodeSLOSlowest, map[string]any{"host": s.Host, "p95Ms": s.Value}))
	}
	return out
}

// worstDomain 状态最差的入口（critical 先于 warning，同级取剩余预算最少的）
func worstDomain(domains []model.DomainSLOResponseV2) string {
	rank := map[string]int{"critical": 2, "warning": 1}
	best := -1
	host := ""
	budget := 0.0
	for _, d := range domains {
		r := rank[d.Status]
		if r > best || (r == best && d.ErrorBudgetRemaining < budget) {
			best, host, budget = r, d.Domain, d.ErrorBudgetRemaining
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
