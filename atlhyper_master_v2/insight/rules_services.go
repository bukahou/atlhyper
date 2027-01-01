package insight

import (
	"context"
	"sort"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/apm"
)

// ServicesSource 服务三页的数据：就是这三页自己显示的视图（结论与页面同一份数，不会说岔）
type ServicesSource interface {
	ListServiceRows(ctx context.Context, clusterID string, win *model.APMWindow, scope apm.ServiceScope) (*model.ServiceListView, error)
	GetServiceDetail(ctx context.Context, clusterID, namespace, name string, win *model.APMWindow, env *string) (*model.ServiceDetailView, error)
	GetServiceMap(ctx context.Context, clusterID string, win *model.APMWindow) (*model.ServiceMapView, error)
}

func bad(st model.ViewStatus) bool { return st.Tone == model.ToneCrit || st.Tone == model.ToneWarn }

// buildServices 服务列表：几个不正常、最要紧的是谁；都正常时说最忙与最慢的；有还说不准的写几个（⛔ 不算进正常里）。
// 网关按页面的时间窗现查过时（req.APM）与页面同一份数，否则用快照（apm.SnapshotWindow）
func buildServices(ctx context.Context, src ServicesSource, req Request) (*model.Insight, error) {
	v, err := src.ListServiceRows(ctx, req.ClusterID, req.APM, apm.ServiceScope{EnvGroup: req.EnvGroup})
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, model.ErrSnapshotNotReady
	}
	return withSpan(servicesInsight(v), windowSpan(req, req.APM != nil, apm.SnapshotWindow)), nil
}

func servicesInsight(v *model.ServiceListView) *model.Insight {
	out := &model.Insight{Tone: model.ToneOK, Actions: []model.InsightAction{{Code: phrases.ActionViewMap, Target: model.InsightTarget{Kind: "map"}}}}
	total := len(v.Items)
	if total == 0 {
		return &model.Insight{Tone: model.ToneUnknown, Headline: model.NewPhrase(phrases.CodeServicesNone, nil)}
	}
	health := v.Facets.Health // 与清单、总览写的个数同一份
	var unsure []model.Phrase
	if health.Unknown > 0 {
		unsure = append(unsure, model.NewPhrase(phrases.CodeServicesUnsure, map[string]any{"count": health.Unknown}))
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
		out.Actions = append([]model.InsightAction{{Code: phrases.ActionViewIncident, Target: model.InsightTarget{Kind: "incident", Ref: root.IncidentID}}}, out.Actions...)
	}
	if len(badRows) > 0 {
		worst := badRows[0] // 列表已按影响排序
		out.Tone = worst.Status.Tone
		out.Headline = model.NewPhrase(phrases.CodeServicesUnhealthy, map[string]any{"total": total, "bad": len(badRows), "worst": worst.Name, "status": worst.Status.Code})
		if root != nil {
			out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeServicesRoot, map[string]any{"name": root.Name}))
		}
		out.Detail = append(out.Detail, releasePhrases(worst.Release, serviceReleaseWords)...)
		if health.OK > 0 {
			out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeServicesOthersOK, map[string]any{"count": health.OK}))
		}
		out.Detail = append(out.Detail, unsure...)
		return out
	}
	if root != nil {
		// 状态都正常但有进行中的事件（如 Pod 反复重启而请求还正常）：不说「都正常」
		out.Tone = model.ToneWarn
		out.Headline = model.NewPhrase(phrases.CodeServicesRoot, map[string]any{"name": root.Name})
		return out
	}
	switch {
	case health.OK == 0 && health.Unknown > 0:
		out.Tone, out.Headline = model.ToneUnknown, unsure[0]
	case health.Unknown > 0:
		out.Headline = model.NewPhrase(phrases.CodeServicesOKSome, map[string]any{"ok": health.OK})
		out.Detail = append(out.Detail, unsure...)
	default:
		out.Headline = model.NewPhrase(phrases.CodeServicesOK, map[string]any{"total": total})
	}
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
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeServicesBusiest, map[string]any{"name": busiest.Name}))
	}
	if slowest != nil && slowest.P95Ms > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeServicesSlowest, map[string]any{"name": slowest.Name, "p95Ms": slowest.P95Ms}))
	}
	return out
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
	return withSpan(mapInsight(g.Within(req.EnvGroup)), windowSpan(req, req.APM != nil, apm.SnapshotWindow)), nil
}

func mapInsight(g *model.ServiceMapView) *model.Insight {
	if len(g.Nodes) == 0 {
		return &model.Insight{Tone: model.ToneUnknown, Headline: model.NewPhrase(phrases.CodeMapNone, nil)}
	}
	out := &model.Insight{Tone: model.ToneOK}
	names := map[string]string{}
	var trouble, released, affected []model.ServiceMapNode
	var root *model.ServiceMapNode // 进行中事件的源头
	for i, n := range g.Nodes {
		names[n.ID] = n.Name
		if n.Kind == "service" && model.ServiceOwnTrouble(n.Status.Code) { // 数据库的归到「哪条调用在失败」
			trouble = append(trouble, n)
		} else if n.Kind == "service" && n.Status.Code == model.ServiceReleaseWorse {
			released = append(released, n)
		} else if n.Kind == "service" && bad(n.Status) {
			affected = append(affected, n)
		}
		if root == nil && n.IncidentID != "" {
			root = &g.Nodes[i]
		}
	}
	var rootPhrases []model.Phrase
	if root != nil {
		out.Actions = append(out.Actions, model.InsightAction{Code: phrases.ActionViewIncident, Target: model.InsightTarget{Kind: "incident", Ref: root.IncidentID}})
		// 出事的那条路（入口一路调到源头）上，时间占比最大的一段
		var heaviest *model.ServiceMapEdge
		for i := range g.Edges {
			if e := &g.Edges[i]; e.OnIncidentPath && e.TimeSharePct >= 1 && (heaviest == nil || e.TimeSharePct > heaviest.TimeSharePct) {
				heaviest = e
			}
		}
		if heaviest != nil {
			rootPhrases = append(rootPhrases, model.NewPhrase(phrases.CodeMapRootPath, map[string]any{"source": names[heaviest.Source], "target": names[heaviest.Target], "pct": heaviest.TimeSharePct}))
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
		out.Headline = model.NewPhrase(phrases.CodeMapTrouble, map[string]any{"count": len(trouble), "first": trouble[0].Name})
		if root != nil {
			out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeMapRoot, map[string]any{"name": root.Name}))
			out.Detail = append(out.Detail, rootPhrases...)
		}
		if trouble[0].Kind == "service" && trouble[0].Namespace != "" {
			out.Actions = append(out.Actions, model.InsightAction{Code: phrases.ActionViewService, Target: model.InsightTarget{Kind: "service", Ref: trouble[0].Namespace + "/" + trouble[0].Name}})
		}
		return out
	}
	if root != nil {
		out.Tone = model.ToneWarn
		if worst == model.ToneCrit {
			out.Tone = model.ToneCrit
		}
		out.Headline = model.NewPhrase(phrases.CodeMapRoot, map[string]any{"name": root.Name})
		out.Detail = append(out.Detail, rootPhrases...)
		return out
	}
	// 入口方块按 SLO 目标判的颜色（ServiceMapNode.Status），结论句读同一个结果
	if entries := entriesOverTarget(g.Nodes); len(entries) > 0 {
		out.Tone = worst
		out.Headline = model.NewPhrase(phrases.CodeMapEntriesOverTarget, map[string]any{"count": len(entries), "first": entries[0].Name})
		return out
	}
	// 线的色调由依赖图按「目标有异常 / 这条调用本身失败」判好（ServiceMapEdge.Tone），结论句读同一个结果
	if failing := failingEdges(g.Edges); len(failing) > 0 {
		out.Tone = failing[0].Tone
		out.Headline = model.NewPhrase(phrases.CodeMapCallsFailing, map[string]any{"count": len(failing), "source": names[failing[0].Source], "target": names[failing[0].Target]})
		return out
	}
	if len(released) > 0 {
		out.Tone = worst
		out.Headline = model.NewPhrase(phrases.CodeMapReleaseWorse, map[string]any{"count": len(released), "first": released[0].Name})
		return out
	}
	if len(affected) > 0 { // 有黄色的方块就不说都正常
		out.Tone = worst
		out.Headline = model.NewPhrase(phrases.CodeMapAffected, map[string]any{"count": len(affected), "first": affected[0].Name})
		return out
	}
	// 条数与图上画的线一致：入口到服务、服务到数据库、流量取整后为 0 的线都算
	out.Headline = model.NewPhrase(phrases.CodeMapOK, map[string]any{"calls": len(g.Edges)})
	if busiest != nil && busiest.RPS > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeMapBusiest, map[string]any{"source": names[busiest.Source], "target": names[busiest.Target], "rps": busiest.RPS}))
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
