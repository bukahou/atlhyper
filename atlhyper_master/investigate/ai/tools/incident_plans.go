package tools

import (
	"context"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// addPlans 方案几项：plansStatus 读到没有（unavailable 时 plans 也是这个状态，不是空数组）；plans 没结束的都在、已结束的最多 maxIncidentPlans 份，
// 没列的几份在 plansFinishedOmitted；previousPlans 同一对象上一起事件留下、没有自动改回的
func addPlans(ctx context.Context, d Deps, detail *aiops.IncidentDetail, out map[string]any) {
	listing, err := d.Plans.ListPlans(ctx, detail.ClusterID, detail.ID, maxIncidentPlans)
	if err != nil {
		log.Warn("读事件的方案失败，工具结果写明没读到", "incident", detail.ID, "err", err)
		out["plansStatus"], out["plans"] = plansUnavailable, map[string]any{"status": plansUnavailable}
		return
	}
	// AI 写的标题与页面同一档权限：没有 ai.analyze 时不给
	reasoning := toolkit.FieldAllowed(ctx, toolkit.Access{Permission: toolkit.PermAIAnalyze, Sensitivity: toolkit.S0Shape})
	row := func(pl *model.ActionPlan) map[string]any {
		title := pl.Title
		if !reasoning {
			title = ""
		}
		return map[string]any{"id": pl.ID, "title": title, "status": pl.Status, "change": pl.Change,
			// 与事件「按方案恢复」同一个判断：只抓剖析的（只读）、种类认不出的为 false
			"changesTarget": pl.Change.ChangesTarget(),
			"approvedBy":    pl.ApprovedBy, "approvedAt": pl.ApprovedAt, "steps": pl.Steps,
			// 待核实：不知道那条指令到底执行没执行，不能当成已经确认（原因 model.PlanVerify*，没有为空串）
			// 三件事分开给：指令执行没有、指标达标没有、事件的恢复能不能算它的作用（model.PlanFacts）
			"facts": pl.Facts,
			// 批准了也不会执行、要人去哪里改（model.PlanEdit*）；空串 = 批准了就会执行，或不在等批准
			"manualEdit":        pl.ManualEdit,
			"needsVerification": pl.NeedsVerification, "previousUnverified": pl.PreviousUnverified}
	}
	plans, previous := make([]map[string]any, 0, len(listing.Plans)), make([]map[string]any, 0, len(listing.Leftover))
	for _, pl := range listing.Plans {
		plans = append(plans, row(pl))
	}
	for _, pl := range listing.Leftover {
		r := row(pl)
		r["incidentId"], r["changeGone"] = pl.IncidentID, pl.ChangeGone
		previous = append(previous, r)
	}
	out["plansStatus"], out["plans"], out["plansFinishedOmitted"], out["previousPlans"] = "ok", plans, listing.FinishedOmitted, previous
}

// plansUnavailable 方案没读到（读库失败）
const plansUnavailable = "unavailable"
