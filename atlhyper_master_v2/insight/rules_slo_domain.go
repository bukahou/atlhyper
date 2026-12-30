package insight

import (
	"context"
	"fmt"
	"math"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/slo"
)

// lowTrafficRequests 目标窗口里的请求少于这个数时，提醒百分比容易失真（10 个请求错 1 个就是 90%）
const lowTrafficRequests = 100

// buildSLODomain SLO 页选中的一个入口（key = 域名）：都按这个入口的目标窗口说 ——
// 没达标时说哪一项没达标（可用性 / P95），达标时把两项与目标并列；再说错误预算还剩多少、按现在的速度多久用完或已经用完；请求太少时提醒百分比失真。
// 数据就是 SLO 页的入口列表（同一份数）；按钮是入口按路由转给的后端服务
func buildSLODomain(ctx context.Context, src SLOSource, req Request) (*model.Insight, error) {
	window, err := sloWindowOf(req)
	if err != nil {
		return nil, err
	}
	if req.Key == "" {
		return nil, fmt.Errorf("%w: 缺少 key（入口域名）", ErrInvalidParams)
	}
	resp, err := src.GetSLODomains(ctx, req.ClusterID, window, "")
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
			page := func(ref string) string { return src.ServicePageRef(ctx, req.ClusterID, ref) }
			out.Actions = backendServiceActions(routes, page)
			if ref, _, ok := topErrorBackend(&resp.Domains[i]); ok {
				out.Actions = errorBackendFirst(out.Actions, page(ref))
			}
			return out, nil
		}
	}
	return nil, ErrNotFound
}

// maxBackendActions 一个入口最多列几个后端服务的按钮（按路由出现的顺序）
const maxBackendActions = 3

// backendServiceActions 「看 <服务>」：入口按路由转给的后端服务，指向 page 给的服务页（同一页只列一次）
func backendServiceActions(routes []*model.SLORouteMapping, page func(ref string) string) []model.InsightAction {
	out := []model.InsightAction{}
	seen := map[string]bool{}
	for _, r := range routes {
		if r == nil || r.Namespace == "" || r.ServiceName == "" {
			continue
		}
		ref := page(r.Namespace + "/" + r.ServiceName)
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
	var target model.SLOTargetSpec
	if d.Target != nil {
		target = *d.Target
	}
	// 和目标比的数都按这个入口的目标窗口（与页面的查看窗口无关），句子里带上窗口
	span := int64(time.Duration(target.WindowDays) * 24 * time.Hour / time.Second)
	s := d.TargetSummary
	switch {
	case !d.TargetWindowCollected:
		out.Tone = model.ToneUnknown
		out.Headline = model.NewPhrase(CodeSLODomainNotCollected, map[string]any{ParamSpan: span})
		return out
	case s == nil || s.TotalRequests == 0:
		out.Tone = model.ToneUnknown
		out.Headline = model.NewPhrase(CodeSLODomainNone, map[string]any{ParamSpan: span})
		if d.PartialData != nil {
			out.Detail = append(out.Detail, partialPhrase(d.PartialData.SpanSeconds, span))
		}
		return out
	case d.PartialData != nil && !d.PartialData.Enough:
		out.Tone = model.ToneUnknown
		out.Headline = model.NewPhrase(CodeSLODomainTooEarly, map[string]any{"dataSeconds": d.PartialData.SpanSeconds, "requests": s.TotalRequests, "failed": s.BadRequests})
		return out
	case d.PartialData != nil:
		out.Detail = append(out.Detail, partialPhrase(d.PartialData.SpanSeconds, span))
	}
	switch d.Status {
	case "critical":
		out.Tone = model.ToneCrit
	case "warning":
		out.Tone = model.ToneWarn
	}

	// 没达标按次数判（与入口状态同一个判法），不按四舍五入过的可用性
	below := target.Availability > 0 && slo.AvailabilityBelow(s.TotalRequests, s.BadRequests, target.Availability)
	slow := target.P95Latency > 0 && s.JudgedP95() > target.P95Latency
	belowPhrase := model.NewPhrase(CodeSLODomainBelow, map[string]any{"availability": floor2(s.Availability), "target": target.Availability, ParamSpan: span})
	slowPhrase := model.NewPhrase(CodeSLODomainSlow, map[string]any{"p95Ms": s.P95Latency, "targetMs": target.P95Latency, ParamSpan: span})
	switch {
	case below:
		out.Headline = belowPhrase
		if slow {
			out.Detail = append(out.Detail, slowPhrase)
		}
	case slow:
		out.Headline = slowPhrase
	case out.Tone != model.ToneOK:
		// 两项都在目标内但状态不是正常（入口取后端里最差的）
		out.Headline = model.NewPhrase(CodeSLODomainBurning, nil)
	default:
		out.Headline = model.NewPhrase(CodeSLODomainOK, map[string]any{
			"availability": floor2(s.Availability), "target": target.Availability, "p95Ms": s.P95Latency, "targetMs": target.P95Latency, ParamSpan: span,
		})
	}

	if _, svc, ok := topErrorBackend(d); ok {
		out.Detail = append(out.Detail, model.NewPhrase(CodeSLODomainErrorsFrom, map[string]any{"service": svc.ServiceName, "pct": svc.share}))
	}
	if b := d.Budget; b != nil {
		switch {
		case b.RemainingPct <= 0:
			out.Detail = append(out.Detail, model.NewPhrase(CodeSLODomainBudgetExhausted, nil))
		case b.ExhaustHours != nil:
			out.Detail = append(out.Detail, model.NewPhrase(CodeSLODomainExhaust, map[string]any{
				"pct": math.Round(b.RemainingPct*10) / 10, "exhaustSeconds": math.Round(*b.ExhaustHours * 3600),
			}))
		default:
			out.Detail = append(out.Detail, model.NewPhrase(CodeSLODomainBudgetLeft, map[string]any{"pct": math.Round(b.RemainingPct*10) / 10}))
		}
	}
	if s.TotalRequests < lowTrafficRequests {
		out.Detail = append(out.Detail, model.NewPhrase(CodeSLODomainLowTraffic, map[string]any{"total": s.TotalRequests, "bad": s.BadRequests, ParamSpan: span}))
	}
	return out
}

// errorsFromMinShare 出错的请求超过这么多（百分比）来自同一个后端时，才说「来自它」
const errorsFromMinShare = 50.0

type backendShare struct {
	ServiceName string
	share       float64
}

// topErrorBackend 目标窗口里出错请求最多的后端服务（入口按后端服务记，能拆开）：两个以上后端、有出错、占比过半时才给
func topErrorBackend(d *model.DomainSLOResponseV2) (string, backendShare, bool) {
	if len(d.Services) < 2 {
		return "", backendShare{}, false
	}
	var total int64
	var top *model.ServiceSLO
	for i := range d.Services {
		svc := &d.Services[i]
		if svc.TargetSummary == nil {
			continue
		}
		total += svc.TargetSummary.BadRequests
		if top == nil || svc.TargetSummary.BadRequests > top.TargetSummary.BadRequests {
			top = svc
		}
	}
	if top == nil || total == 0 {
		return "", backendShare{}, false
	}
	share := math.Round(float64(top.TargetSummary.BadRequests)/float64(total)*1000) / 10
	if share <= errorsFromMinShare {
		return "", backendShare{}, false
	}
	return top.Namespace + "/" + top.ServiceName, backendShare{ServiceName: top.ServiceName, share: share}, true
}

// errorBackendFirst 出错最多的那个后端的按钮排到最前（不在按钮里时不动）
func errorBackendFirst(actions []model.InsightAction, ref string) []model.InsightAction {
	for i, a := range actions {
		if a.Target.Ref == ref && i > 0 {
			out := append([]model.InsightAction{a}, actions[:i]...)
			return append(out, actions[i+1:]...)
		}
	}
	return actions
}

// floor2 可用性保留两位小数，向下取：四舍五入会把 99.895 写成 99.9，看着和目标一样却「没达标」
func floor2(v float64) float64 {
	return math.Floor(v*100) / 100
}
