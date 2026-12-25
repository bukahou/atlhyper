package insight

import (
	"context"
	"sort"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
)

// ServicesSource 服务三页的数据：就是这三页自己显示的视图（结论与页面同一份数，不会说岔）
type ServicesSource interface {
	ListServiceRows(ctx context.Context, clusterID string, win *model.APMWindow, env *string) (*model.ServiceListView, error)
	GetServiceDetail(ctx context.Context, clusterID, namespace, name string, win *model.APMWindow, env *string) (*model.ServiceDetailView, error)
	GetServiceMap(ctx context.Context, clusterID string, win *model.APMWindow) (*model.ServiceMapView, error)
}

func bad(st model.ViewStatus) bool { return st.Tone == model.ToneCrit || st.Tone == model.ToneWarn }

// buildServices 服务列表：几个不正常、最要紧的是谁；都正常时说最忙与最慢的。
// 网关按页面的时间窗现查过时（req.APM）与页面同一份数，否则用快照（apm.SnapshotWindow）
func buildServices(ctx context.Context, src ServicesSource, req Request) (*model.Insight, error) {
	v, err := src.ListServiceRows(ctx, req.ClusterID, req.APM, nil)
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, model.ErrSnapshotNotReady
	}
	return withSpan(servicesInsight(v), windowSpan(req, req.APM != nil, apm.SnapshotWindow)), nil
}

func servicesInsight(v *model.ServiceListView) *model.Insight {
	out := &model.Insight{Tone: model.ToneOK, Actions: []model.InsightAction{{Code: ActionViewMap, Target: model.InsightTarget{Kind: "map"}}}}
	total := len(v.Items)
	if total == 0 {
		return &model.Insight{Tone: model.ToneUnknown, Headline: model.NewPhrase(CodeServicesNone, nil)}
	}
	var badRows []model.ServiceRow
	var root *model.ServiceRow // 进行中事件的源头（列表已按影响排序，取第一个）
	for i, r := range v.Items {
		if bad(r.Status) {
			badRows = append(badRows, r)
		}
		if root == nil && r.IncidentID != "" {
			root = &v.Items[i]
		}
	}
	if root != nil {
		out.Actions = append([]model.InsightAction{{Code: ActionViewIncident, Target: model.InsightTarget{Kind: "incident", Ref: root.IncidentID}}}, out.Actions...)
	}
	if len(badRows) > 0 {
		worst := badRows[0] // 列表已按影响排序
		out.Tone = worst.Status.Tone
		out.Headline = model.NewPhrase(CodeServicesUnhealthy, map[string]any{"total": total, "bad": len(badRows), "worst": worst.Name, "status": worst.Status.Code})
		if root != nil {
			out.Detail = append(out.Detail, model.NewPhrase(CodeServicesRoot, map[string]any{"name": root.Name}))
		}
		if n := total - len(badRows); n > 0 {
			out.Detail = append(out.Detail, model.NewPhrase(CodeServicesOthersOK, map[string]any{"count": n}))
		}
		return out
	}
	if root != nil {
		// 状态都正常但有进行中的事件（如 Pod 反复重启而请求还正常）：不说「都正常」
		out.Tone = model.ToneWarn
		out.Headline = model.NewPhrase(CodeServicesRoot, map[string]any{"name": root.Name})
		return out
	}
	out.Headline = model.NewPhrase(CodeServicesOK, map[string]any{"total": total})
	var busiest, slowest *model.ServiceRow
	for i := range v.Items {
		r := &v.Items[i]
		if busiest == nil || r.RPS > busiest.RPS {
			busiest = r
		}
		if slowest == nil || r.P95Ms > slowest.P95Ms {
			slowest = r
		}
	}
	if busiest != nil && busiest.RPS > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(CodeServicesBusiest, map[string]any{"name": busiest.Name}))
	}
	if slowest != nil && slowest.P95Ms > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(CodeServicesSlowest, map[string]any{"name": slowest.Name, "p95Ms": slowest.P95Ms}))
	}
	return out
}

// vsUsualMin P99 到平时的这么多倍以上才说「是平时的几倍」（引擎判出异常是前提）
const vsUsualMin = 1.5

// buildService 服务详情：是它自己慢还是被下游拖累、比平时慢几倍，时间花在哪个下游上，自己的 CPU 与内存，Pod 有没有没就绪的；
// 没有链路数据、这段时间没有请求、要先选环境时只说这一点与 Pod；key = namespace/name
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

func serviceInsight(d *model.ServiceDetailView) *model.Insight {
	st := d.Service.Status
	out := &model.Insight{Tone: st.Tone}
	switch {
	case d.EnvironmentRequired:
		out.Headline = model.NewPhrase(CodeServiceEnvRequired, map[string]any{"count": len(d.Environments)})
	case !d.Service.Traced && d.SeenInTraces:
		out.Headline = model.NewPhrase(CodeServiceNoRequests, nil)
	case !d.Service.Traced:
		out.Headline = model.NewPhrase(CodeServiceUntraced, nil)
	case st.Code == model.ServiceSlow:
		out.Headline = model.NewPhrase(CodeServiceSlow, map[string]any{"p95Ms": d.Service.P95Ms, "errorPct": d.Service.ErrorPct})
	case st.Code == model.ServiceAffected:
		out.Headline = model.NewPhrase(CodeServiceAffected, nil)
	case st.Code == model.ServiceOK:
		out.Headline = model.NewPhrase(CodeServiceOK, map[string]any{"p95Ms": d.Service.P95Ms})
	default:
		out.Headline = model.NewPhrase(CodeServiceUnknown, map[string]any{"p95Ms": d.Service.P95Ms})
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
	if len(d.Operations) > 0 && st.Code == model.ServiceOK {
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

// buildMap 依赖图：哪些服务自己出了问题；没有服务出问题但有调用的线失败时点出最重的那条；都正常时说图上几条线、最忙的一条（时间窗同 buildServices）
func buildMap(ctx context.Context, src ServicesSource, req Request) (*model.Insight, error) {
	g, err := src.GetServiceMap(ctx, req.ClusterID, req.APM)
	if err != nil {
		return nil, err
	}
	if g == nil {
		return nil, model.ErrSnapshotNotReady
	}
	return withSpan(mapInsight(g), windowSpan(req, req.APM != nil, apm.SnapshotWindow)), nil
}

func mapInsight(g *model.ServiceMapView) *model.Insight {
	if len(g.Nodes) == 0 {
		return &model.Insight{Tone: model.ToneUnknown, Headline: model.NewPhrase(CodeMapNone, nil)}
	}
	out := &model.Insight{Tone: model.ToneOK}
	names := map[string]string{}
	var trouble []model.ServiceMapNode
	var root *model.ServiceMapNode // 进行中事件的源头
	for i, n := range g.Nodes {
		names[n.ID] = n.Name
		if n.Kind == "service" && n.Status.Code == model.ServiceSlow { // 数据库的归到「哪条调用在失败」
			trouble = append(trouble, n)
		}
		if root == nil && n.IncidentID != "" {
			root = &g.Nodes[i]
		}
	}
	var rootPhrases []model.Phrase
	if root != nil {
		out.Actions = append(out.Actions, model.InsightAction{Code: ActionViewIncident, Target: model.InsightTarget{Kind: "incident", Ref: root.IncidentID}})
		// 出事的那条路（入口一路调到源头）上，时间占比最大的一段
		var heaviest *model.ServiceMapEdge
		for i := range g.Edges {
			if e := &g.Edges[i]; e.OnIncidentPath && e.TimeSharePct >= 1 && (heaviest == nil || e.TimeSharePct > heaviest.TimeSharePct) {
				heaviest = e
			}
		}
		if heaviest != nil {
			rootPhrases = append(rootPhrases, model.NewPhrase(CodeMapRootPath, map[string]any{"source": names[heaviest.Source], "target": names[heaviest.Target], "pct": heaviest.TimeSharePct}))
		}
	}
	var busiest *model.ServiceMapEdge
	for i := range g.Edges {
		if e := &g.Edges[i]; busiest == nil || e.RPS > busiest.RPS {
			busiest = e
		}
	}
	// 整句的轻重与图上的颜色读同一个判断：方块（含入口、数据库）与线里最重的那个
	worst := worstDrawnTone(g)
	if len(trouble) > 0 {
		out.Tone = worst
		out.Headline = model.NewPhrase(CodeMapTrouble, map[string]any{"count": len(trouble), "first": trouble[0].Name})
		if root != nil {
			out.Detail = append(out.Detail, model.NewPhrase(CodeMapRoot, map[string]any{"name": root.Name}))
			out.Detail = append(out.Detail, rootPhrases...)
		}
		if trouble[0].Kind == "service" && trouble[0].Namespace != "" {
			out.Actions = append(out.Actions, model.InsightAction{Code: ActionViewService, Target: model.InsightTarget{Kind: "service", Ref: trouble[0].Namespace + "/" + trouble[0].Name}})
		}
		return out
	}
	if root != nil {
		out.Tone = model.ToneWarn
		if worst == model.ToneCrit {
			out.Tone = model.ToneCrit
		}
		out.Headline = model.NewPhrase(CodeMapRoot, map[string]any{"name": root.Name})
		out.Detail = append(out.Detail, rootPhrases...)
		return out
	}
	// 入口方块按 SLO 目标判的颜色（ServiceMapNode.Status），结论句读同一个结果
	if entries := entriesOverTarget(g.Nodes); len(entries) > 0 {
		out.Tone = worst
		out.Headline = model.NewPhrase(CodeMapEntriesOverTarget, map[string]any{"count": len(entries), "first": entries[0].Name})
		return out
	}
	// 线的色调由依赖图按「目标有异常 / 这条调用本身失败」判好（ServiceMapEdge.Tone），结论句读同一个结果
	if failing := failingEdges(g.Edges); len(failing) > 0 {
		out.Tone = failing[0].Tone
		out.Headline = model.NewPhrase(CodeMapCallsFailing, map[string]any{"count": len(failing), "source": names[failing[0].Source], "target": names[failing[0].Target]})
		return out
	}
	// 条数与图上画的线一致：入口到服务、服务到数据库、流量取整后为 0 的线都算
	out.Headline = model.NewPhrase(CodeMapOK, map[string]any{"calls": len(g.Edges)})
	if busiest != nil && busiest.RPS > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(CodeMapBusiest, map[string]any{"source": names[busiest.Source], "target": names[busiest.Target], "rps": busiest.RPS}))
	}
	return out
}

// entriesOverTarget 按 SLO 目标判成 warn / crit 的入口，crit 在前
func entriesOverTarget(nodes []model.ServiceMapNode) []model.ServiceMapNode {
	var out []model.ServiceMapNode
	for _, n := range nodes {
		if n.Kind == "entry" && (n.Status.Tone == model.ToneWarn || n.Status.Tone == model.ToneCrit) {
			out = append(out, n)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Status.Tone == model.ToneCrit && out[j].Status.Tone != model.ToneCrit
	})
	return out
}

// worstDrawnTone 图上画出来的方块与线里最重的颜色（warn / crit；都不是时为 warn，只在已知有问题时用）
func worstDrawnTone(g *model.ServiceMapView) model.Tone {
	worst := model.ToneWarn
	for _, n := range g.Nodes {
		if n.Status.Tone == model.ToneCrit {
			return model.ToneCrit
		}
	}
	for _, e := range g.Edges {
		if e.Tone == model.ToneCrit {
			return model.ToneCrit
		}
	}
	return worst
}

// failingEdges 色调是 warn / crit 的线：crit 在前，同样重的流量大的在前（同样大的保持原来的先后）
func failingEdges(edges []model.ServiceMapEdge) []model.ServiceMapEdge {
	var out []model.ServiceMapEdge
	for _, e := range edges {
		if e.Tone == model.ToneWarn || e.Tone == model.ToneCrit {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if ci, cj := out[i].Tone == model.ToneCrit, out[j].Tone == model.ToneCrit; ci != cj {
			return ci
		}
		return out[i].RPS > out[j].RPS
	})
	return out
}
