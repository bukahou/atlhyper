package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type actionPlanDialect struct{ portable.ActionPlanDialect }

func (d *actionPlanDialect) InsertUnlessOpen(p *database.ActionPlan, open []string) (string, []any) {
	same, args := portable.OpenSame(p, open)
	return `INSERT INTO action_plans (` + portable.ActionPlanColumns + `) SELECT ` + portable.ActionPlanPlaceholders + ` WHERE NOT EXISTS (SELECT 1` + same + `)`,
		append(portable.ActionPlanValues(p), args...)
}

func (d *actionPlanDialect) InsertStep(s database.ActionPlanStep) (string, []any) {
	return `INSERT INTO action_plan_steps (plan_id, seq, at, status, actor, command_id, code, confirmed_by, unmet, detail)
		SELECT ?, COALESCE(MAX(seq), 0) + 1, ?, ?, ?, ?, ?, ?, ?, ? FROM action_plan_steps WHERE plan_id = ?`,
		[]any{s.PlanID, portable.UTCStamp(s.At), s.Status, s.Actor, s.CommandID, s.Code, s.ConfirmedBy, s.UnmetJSON, s.DetailJSON, s.PlanID}
}

func (d *actionPlanDialect) UpdateFromGuarded(p *database.ActionPlan, from string, guard database.ActionPlanGuard) (string, []any) {
	q, args := d.UpdateFrom(p, from)
	if guard.ReportRole != "" {
		cond, condArgs := d.NewerReport(p.ReportID, guard.ReportRole)
		q, args = q+" AND NOT ("+cond+")", append(args, condArgs...)
	}
	if guard.Incident != nil {
		cond, condArgs := d.IncidentMoved(*guard.Incident)
		q, args = q+" AND NOT ("+cond+")", append(args, condArgs...)
	}
	if guard.PreviousVerified {
		// 条件同 PreviousUnverified：MySQL 不让直接查正在改的那张表，先取成一张临时的（DISTINCT 让它不被并回外层）
		q += ` AND NOT EXISTS (SELECT 1 FROM (SELECT DISTINCT id FROM action_plans
			WHERE cluster_id = ? AND target_key = ? AND needs_verification != '' AND id != ?) unverified)`
		args = append(args, p.ClusterID, p.TargetKey, p.ID)
	}
	return q, args
}

// IsTargetBusy action_plans 上只有「同一对象一个进行中」这一个唯一索引（id 是主键，插入时不会撞）
func (d *actionPlanDialect) IsTargetBusy(err error) bool {
	return violatesUnique(err)
}
