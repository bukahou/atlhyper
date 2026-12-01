package insight

import (
	"context"
	"fmt"
	"math"

	"AtlHyper/atlhyper_master_v2/model"
	slomodel "AtlHyper/model_v3/slo"
)

// lowTrafficRequests 窗口内的请求少于这个数时，提醒百分比容易失真（10 个请求错 1 个就是 90%）
const lowTrafficRequests = 100

// buildSLODomain SLO 页选中的一个入口（key = 域名，窗口与页面相同）：
// 没达标时说哪一项没达标（可用性 / P95），达标时把两项与目标并列；再说错误预算还剩多少或按现在的速度多久用完；请求太少时提醒百分比失真。
// 数据就是 SLO 页的入口列表（同一个窗口、同一份数）；按钮是入口按路由转给的后端服务
func buildSLODomain(ctx context.Context, src SLOSource, req Request) (*model.Insight, error) {
	window := req.Window
	if window == "" {
		window = slomodel.DefaultWindow
	}
	if err := slomodel.CheckWindow(window); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
	}
	if req.Key == "" {
		return nil, fmt.Errorf("%w: 缺少 key（入口域名）", ErrInvalidParams)
	}
	resp, err := src.GetSLODomains(ctx, req.ClusterID, window)
	if err != nil {
		return nil, err
	}
	for i := range resp.Domains {
		if resp.Domains[i].Domain == req.Key {
			out := sloDomainInsight(&resp.Domains[i])
			routes, err := src.GetSLORouteMappingsByDomain(ctx, req.ClusterID, req.Key)
			if err != nil {
				return nil, fmt.Errorf("读入口的路由对应: %w", err)
			}
			out.Actions = backendServiceActions(routes)
			return out, nil
		}
	}
	return nil, ErrNotFound
}

// maxBackendActions 一个入口最多列几个后端服务的按钮（按路由出现的顺序）
const maxBackendActions = 3

// backendServiceActions 「看 <服务>」：入口按路由转给的后端服务（同一个服务挂多条路径只列一次）。
// 只给跳转，不说错误来自哪个后端：入口的请求与错误是网关按域名统计的，没有按后端拆开
func backendServiceActions(routes []*model.SLORouteMapping) []model.InsightAction {
	out := []model.InsightAction{}
	seen := map[string]bool{}
	for _, r := range routes {
		if r == nil || r.Namespace == "" || r.ServiceName == "" {
			continue
		}
		ref := r.Namespace + "/" + r.ServiceName
		if seen[ref] {
			continue
		}
		seen[ref] = true
		out = append(out, model.InsightAction{Code: ActionViewService, Target: model.InsightTarget{Kind: "service", Ref: ref}})
		if len(out) == maxBackendActions {
			break
		}
	}
	return out
}

func sloDomainInsight(d *model.DomainSLOResponseV2) *model.Insight {
	out := &model.Insight{Tone: model.ToneOK, Detail: []model.Phrase{}, Actions: []model.InsightAction{}}
	s := d.Summary
	if s == nil || s.TotalRequests == 0 {
		out.Tone = model.ToneUnknown
		out.Headline = model.NewPhrase(CodeSLODomainNone, nil)
		return out
	}
	switch d.Status {
	case "critical":
		out.Tone = model.ToneCrit
	case "warning":
		out.Tone = model.ToneWarn
	}

	var target model.SLOTargetSpec
	if d.Target != nil {
		target = *d.Target
	}
	below := target.Availability > 0 && s.Availability < target.Availability
	slow := target.P95Latency > 0 && s.P95Latency > target.P95Latency
	belowPhrase := model.NewPhrase(CodeSLODomainBelow, map[string]any{"availability": floor2(s.Availability), "target": target.Availability})
	slowPhrase := model.NewPhrase(CodeSLODomainSlow, map[string]any{"p95Ms": s.P95Latency, "targetMs": target.P95Latency})
	switch {
	case below:
		out.Headline = belowPhrase
		if slow {
			out.Detail = append(out.Detail, slowPhrase)
		}
	case slow:
		out.Headline = slowPhrase
	case out.Tone != model.ToneOK:
		// 两项都在目标内但状态不是正常：预算烧得快（多窗口燃烧率判的）
		out.Headline = model.NewPhrase(CodeSLODomainBurning, nil)
	default:
		out.Headline = model.NewPhrase(CodeSLODomainOK, map[string]any{
			"availability": floor2(s.Availability), "target": target.Availability, "p95Ms": s.P95Latency, "targetMs": target.P95Latency,
		})
	}

	if b := d.Budget; b != nil {
		if b.ExhaustHours > 0 {
			out.Detail = append(out.Detail, model.NewPhrase(CodeSLODomainExhaust, map[string]any{
				"pct": math.Round(b.RemainingPct*10) / 10, "exhaustSeconds": math.Round(b.ExhaustHours * 3600),
			}))
		} else {
			out.Detail = append(out.Detail, model.NewPhrase(CodeSLODomainBudgetLeft, map[string]any{"pct": math.Round(b.RemainingPct*10) / 10}))
		}
	}
	if s.TotalRequests < lowTrafficRequests {
		out.Detail = append(out.Detail, model.NewPhrase(CodeSLODomainLowTraffic, map[string]any{"total": s.TotalRequests, "bad": s.BadRequests}))
	}
	return out
}

// floor2 可用性保留两位小数，向下取：四舍五入会把 99.895 写成 99.9，看着和目标一样却「没达标」
func floor2(v float64) float64 {
	return math.Floor(v*100) / 100
}
