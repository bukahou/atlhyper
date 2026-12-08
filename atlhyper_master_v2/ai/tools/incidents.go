package tools

import (
	"context"
	"fmt"
	"math"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
)

// 事件类问题先用事件自己的事实：页面上的阶段（进行中 / 恢复观察 / 已关闭）、处理人与是否按方案恢复、调查结论与把握、方案与结果。
// 列表与详情调事件页同一个查询（带查询层补的条件名、处理人、复盘状态）；调查结论按 ai.analyze、方案按 commands.read 给（与页面同一档权限）

// 事件在页面上的阶段
const (
	phaseActive     = "active"     // 进行中（warning / incident）
	phaseRecovering = "recovering" // 恢复观察（recovery：风险已回落，观察期满才关闭）
	phaseClosed     = "closed"     // 已关闭（stable）
)

const (
	maxIncidentTimeline = 15
	maxIncidentEvidence = 5
	maxIncidentPlans    = 10
)

type recentIncidentsParams struct {
	Phase string `json:"phase,omitempty" jsonschema:"active = 进行中；recovering = 恢复观察中；closed = 已关闭；不填 = 还没关闭的（进行中 + 恢复观察）"`
	Limit int    `json:"limit,omitempty" jsonschema:"最多几起（不填为 10）"`
}

type incidentDetailParams struct {
	IncidentID string `json:"incident_id" jsonschema:"事件编号，如 inc-1737364200（从 get_recent_incidents 或上下文里取）"`
}

func phaseOf(state aiops.EntityState) string {
	switch state {
	case aiops.StateRecovery:
		return phaseRecovering
	case aiops.StateStable, aiops.StateHealthy:
		return phaseClosed
	}
	return phaseActive
}

// recurWithinText 同一轮的门槛写成给模型看的时长（与推进事件时同一个常数）
var recurWithinText = fmt.Sprintf("%d 分钟", model.IncidentRecurWithinSeconds/60)

// riskPct 风险分写成百分制（与页面同一个写法）
func riskPct(r float64) int { return int(math.Round(r * 100)) }

// coGroupFieldText 两个查事件的工具里 coGroup 字段的说明
const coGroupFieldText = "在同一时刻一起出问题的一组里的带 coGroup（id 是组编号、即代表那一起的事件号，representative 这一起是不是代表，size 组里几起，详情另给 members 各起的事件号）：" +
	"同一条检测在几个对象上几乎同时触发，只是同时发生，不是因果上的源头（因果上的源头看 rootIncidentId）；一组只自动调查代表那一起，调查结论看代表的。"

func recentIncidentsTool(d Deps, listLimit func(string) func(*jsonschema.Schema)) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[recentIncidentsParams]{
		Name: "get_recent_incidents",
		Description: "事件列表，与事件页同一份：每起的主体、严重度、峰值风险分（0–100）、阶段（active 进行中 / recovering 恢复观察 / closed 已关闭）、" +
			"开始与关闭时间、来源（系统发现 / 告警条件，条件开的带条件名；调用人没有通知设置权限时条件名隐去，conditionHidden 为真）、处理人状态（有人认领 / 没人认领 / 按方案恢复 / 自己恢复）、" +
			"有权限时带这起事件自己的调查结论（根因与把握）；counts 是进行中与恢复观察中各几起。" + coGroupFieldText +
			"复发过的多给 segments（共几段）、segmentStartedAt（最后一段的开始）、roundStartedAt 与 roundFirstSegment（这一轮的起点、从第几段起：" +
			"往前各段与上一段的恢复相隔不到 " + recurWithinText + " 的算同一轮）；判断什么时候开始、哪些变更在它之前，以 roundStartedAt 为准。" +
			"问「现在有几起事件、各是什么原因」时先用它，原因以事件自己的结论为准；要看一起的证据、时间线与方案用 get_incident。",
		Permission:  toolkit.PermAIOpsRead,
		Sensitivity: toolkit.S0Shape,
		Refine: func(s *jsonschema.Schema) {
			s.Properties["phase"].Enum = []any{phaseActive, phaseRecovering, phaseClosed}
			listLimit("limit")(s)
		},
		Handler: func(ctx context.Context, clusterID string, p recentIncidentsParams) (string, error) {
			if d.Incidents == nil {
				return "", errNotWired("事件")
			}
			return recentIncidents(ctx, d, clusterID, p)
		},
	})
}

func recentIncidents(ctx context.Context, d Deps, clusterID string, p recentIncidentsParams) (string, error) {
	limit := orDefault(p.Limit, 10)
	query := func(opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
		opts.ClusterID, opts.Limit = clusterID, limit
		list, total, err := d.Incidents.GetAIOpsIncidents(ctx, opts)
		if err != nil {
			return nil, 0, fmt.Errorf("读事件列表失败: %w", err)
		}
		return list, total, nil
	}
	active, activeTotal, err := query(aiops.IncidentQueryOpts{Phase: aiops.PhaseActive})
	if err != nil {
		return "", err
	}
	recovering, recoveringTotal, err := query(aiops.IncidentQueryOpts{State: string(aiops.StateRecovery)})
	if err != nil {
		return "", err
	}
	var list []*aiops.Incident
	switch p.Phase {
	case phaseActive:
		list = active
	case phaseRecovering:
		list = recovering
	case phaseClosed:
		if list, _, err = query(aiops.IncidentQueryOpts{State: string(aiops.StateStable)}); err != nil {
			return "", err
		}
	default:
		list = append(append(list, active...), recovering...)
	}
	if len(list) > limit {
		list = list[:limit]
	}
	conclusions := toolkit.FieldAllowed(ctx, toolkit.Access{Permission: toolkit.PermAIAnalyze, Sensitivity: toolkit.S0Shape})
	conditions := conditionSpecificsAllowed(ctx)
	items := make([]map[string]any, 0, len(list))
	for _, inc := range list {
		if !conditions {
			inc = inc.WithoutConditionSpecifics()
		}
		item := incidentRow(inc)
		if conclusions {
			item["conclusion"] = conclusionOf(ctx, d, inc.ID)
		}
		items = append(items, item)
	}
	out := map[string]any{
		"counts":    map[string]int{phaseActive: activeTotal, phaseRecovering: recoveringTotal},
		"incidents": items, "showing": len(items),
	}
	if !conclusions {
		out["conclusionHidden"] = true
	}
	return marshal(out)
}

// incidentRow 一起事件在列表里的样子（与事件页同一份字段，风险分是百分制）。
// 条件与自带检测开的事件：峰值风险是按严重度换算的常数（riskBasis = severity），不给数，看 severity
func incidentRow(inc *aiops.Incident) map[string]any {
	basis := aiops.RiskBasisOf(inc.Source)
	row := map[string]any{
		"id": inc.ID, "subject": aiops.DescribeEntity(inc.Subject), "subjectType": inc.SubjectType,
		"severity": inc.Severity, "riskBasis": basis, "phase": phaseOf(inc.State), "state": inc.State,
		"startedAt": inc.StartedAt, "resolvedAt": inc.ResolvedAt, "source": inc.Source, "conditionName": inc.ConditionName, "conditionHidden": inc.ConditionHidden,
		"ownerStatus": inc.OwnerStatus, "planRecovery": inc.PlanRecovery, "recurrence": inc.Recurrence,
		"rootIncidentId": inc.RootIncidentID, "postmortemStatus": inc.PostmortemStatus,
	}
	if basis == aiops.RiskBasisEngine {
		row["peakRisk"] = riskPct(inc.PeakRisk)
	}
	if g := inc.CoGroup; g != nil {
		row["coGroup"] = coGroupOf(g)
	}
	if inc.Recurrence > 0 {
		// 复发过的：共几段、最后一段的开始；这一轮的起点与从第几段起（判断「事件什么时候开始」按这一轮）
		row["segments"], row["segmentStartedAt"] = inc.Episodes, inc.LastActiveAt
		row["roundStartedAt"], row["roundFirstSegment"] = inc.RoundStartedAt, inc.RoundFirstEpisode
	}
	return row
}

// coGroupOf 同一时刻一起出问题的那一组（与事件接口的 coGroup 同一份）：组编号（= 代表的事件号）、这一起是不是代表、组里几起；
// 接口给了组里各起时带上它们的事件号
func coGroupOf(g *aiops.IncidentCoGroup) map[string]any {
	out := map[string]any{"id": g.ID, "representative": g.Representative, "size": g.Size}
	if len(g.Members) > 0 {
		ids := make([]string, 0, len(g.Members))
		for _, m := range g.Members {
			ids = append(ids, m.IncidentID)
		}
		out["members"] = ids
	}
	return out
}

// conclusionOf 事件最近一次调查的结论（与事件页的调查结论同一份）；还没查、正在查、查失败时只给状态
func conclusionOf(ctx context.Context, d Deps, incidentID string) map[string]any {
	var allow func(string) bool
	if inv, ok := toolkit.InvocationFrom(ctx); ok {
		allow = inv.Allow
	}
	invest, err := d.Incidents.GetIncidentInvestigation(ctx, incidentID, allow)
	if err != nil || invest == nil {
		return map[string]any{"status": "unavailable"}
	}
	out := map[string]any{"status": invest.Status, "at": invest.StartedAt}
	if f := invest.Findings; f.RootCause.Statement != "" {
		out["rootCause"] = f.RootCause.Statement
		out["confidencePct"] = int(math.Round(f.Confidence * 100))
		if f.Summary != "" {
			out["summary"] = f.Summary
		}
	}
	return out
}

func incidentDetailTool(d Deps) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[incidentDetailParams]{
		Name: "get_incident",
		Refs: func(p incidentDetailParams) []toolkit.Ref { return incidentRef(p.IncidentID) },
		Description: fmt.Sprintf("一起事件的详情，与事件详情页同一份：阶段、严重度、峰值风险分（0–100）、开始与关闭时间、"+
			"条件开的事件带条件名与它盯的对象（一种错误时是指纹、服务、类型、操作）、主证据与证据（最多 %d 条）、时间线（最近 %d 条）、处理人状态；"+coGroupFieldText+
			"有权限时带调查结论（根因、把握、证实 / 排除 / 还不确定）与方案（改了什么、谁批准、执行与结果，最多 %d 个）。"+
			"问某起事件的原因、现在怎么样时先用它，已经有的结论与方案不要重查一遍；事件盯的是一种错误时再用 query_errors 按指纹看。",
			maxIncidentEvidence, maxIncidentTimeline, maxIncidentPlans),
		Permission:  toolkit.PermAIOpsRead,
		Sensitivity: toolkit.S0Shape,
		Handler: func(ctx context.Context, _ string, p incidentDetailParams) (string, error) {
			if d.Incidents == nil {
				return "", errNotWired("事件")
			}
			detail, err := d.Incidents.GetAIOpsIncidentDetail(ctx, p.IncidentID)
			if err != nil {
				return "", fmt.Errorf("读事件详情失败: %w", err)
			}
			if detail == nil {
				return "", fmt.Errorf("%w：没有事件 %s", toolkit.ErrInvalidParams, p.IncidentID)
			}
			return marshal(incidentDetailForModel(ctx, d, detail))
		},
	})
}

// conditionSpecificsAllowed 调用人能不能看自定告警条件的名字与阈值（与事件接口同一个权限：aiops.ConditionSpecificsPermission）
func conditionSpecificsAllowed(ctx context.Context) bool {
	return toolkit.FieldAllowed(ctx, toolkit.Access{Permission: aiops.ConditionSpecificsPermission, Sensitivity: toolkit.S0Shape})
}

func incidentDetailForModel(ctx context.Context, d Deps, detail *aiops.IncidentDetail) map[string]any {
	if !conditionSpecificsAllowed(ctx) {
		detail = detail.WithoutConditionSpecifics()
	}
	out := incidentRow(&detail.Incident)
	content := toolkit.FieldAllowed(ctx, toolkit.Access{Permission: toolkit.PermTracesRead, Sensitivity: toolkit.S1Content})
	out["conditionTarget"] = d.Incidents.GetIncidentConditionTarget(ctx, &detail.Incident).ForReader(content)
	out["headline"], out["evidenceStatus"], out["impact"] = detail.Headline, detail.EvidenceStatus, detail.Impact
	ev := detail.Evidence
	out["evidence"] = ev[:min(len(ev), maxIncidentEvidence)]
	tl := detail.TimelineView
	out["timeline"] = tl[max(0, len(tl)-maxIncidentTimeline):]
	if toolkit.FieldAllowed(ctx, toolkit.Access{Permission: toolkit.PermAIAnalyze, Sensitivity: toolkit.S0Shape}) {
		out["conclusion"] = fullConclusionOf(ctx, d, detail.ID)
	} else {
		out["conclusionHidden"] = true
	}
	if d.Plans != nil && toolkit.FieldAllowed(ctx, toolkit.Access{Permission: toolkit.PermCommandsRead, Sensitivity: toolkit.S0Shape}) {
		out["plans"] = plansOf(ctx, d, detail)
	}
	return out
}

func fullConclusionOf(ctx context.Context, d Deps, incidentID string) map[string]any {
	out := conclusionOf(ctx, d, incidentID)
	if _, ok := out["rootCause"]; !ok {
		return out
	}
	var allow func(string) bool
	if inv, ok := toolkit.InvocationFrom(ctx); ok {
		allow = inv.Allow
	}
	invest, err := d.Incidents.GetIncidentInvestigation(ctx, incidentID, allow)
	if err != nil || invest == nil {
		return out
	}
	statements := func(points []model.InvestigationPoint) []string {
		s := make([]string, 0, len(points))
		for _, p := range points {
			s = append(s, p.Statement)
		}
		return s
	}
	out["confirmed"], out["ruledOut"], out["open"] = statements(invest.Findings.Confirmed), statements(invest.Findings.RuledOut), statements(invest.Findings.Open)
	return out
}

func plansOf(ctx context.Context, d Deps, detail *aiops.IncidentDetail) any {
	plans, err := d.Plans.List(ctx, detail.ClusterID, detail.ID)
	if err != nil {
		return map[string]any{"status": "unavailable"}
	}
	// AI 写的标题与页面同一档权限：没有 ai.analyze 时不给
	reasoning := toolkit.FieldAllowed(ctx, toolkit.Access{Permission: toolkit.PermAIAnalyze, Sensitivity: toolkit.S0Shape})
	out := make([]map[string]any, 0, min(len(plans), maxIncidentPlans))
	for _, pl := range plans {
		if len(out) == maxIncidentPlans {
			break
		}
		title := pl.Title
		if !reasoning {
			title = ""
		}
		out = append(out, map[string]any{"id": pl.ID, "title": title, "status": pl.Status, "change": pl.Change,
			"approvedBy": pl.ApprovedBy, "approvedAt": pl.ApprovedAt, "steps": pl.Steps})
	}
	return out
}
