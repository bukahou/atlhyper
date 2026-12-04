package sqlite

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type actionPlanDialect struct{}

const actionPlanColumns = `id, cluster_id, incident_id, source, report_id, title, rationale, change_json, before_json, criteria_json,
	watch_seconds, reversible, status, target_key, created_at, updated_at, approved_by, approved_at`

func optStamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return utcStamp(t)
}

func (d *actionPlanDialect) Insert(p *database.ActionPlan) (string, []any) {
	return `INSERT INTO action_plans (` + actionPlanColumns + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		[]any{p.ID, p.ClusterID, p.IncidentID, p.Source, p.ReportID, p.Title, p.Rationale, p.ChangeJSON, p.BeforeJSON, p.CriteriaJSON,
			p.WatchSeconds, boolToInt(p.Reversible), p.Status, p.TargetKey, utcStamp(p.CreatedAt), utcStamp(p.UpdatedAt), p.ApprovedBy, optStamp(p.ApprovedAt)}
}

func (d *actionPlanDialect) InsertStep(s database.ActionPlanStep) (string, []any) {
	return `INSERT INTO action_plan_steps (plan_id, seq, at, status, actor, command_id, code)
		VALUES (?, (SELECT COALESCE(MAX(seq), 0) + 1 FROM action_plan_steps WHERE plan_id = ?), ?, ?, ?, ?, ?)`,
		[]any{s.PlanID, s.PlanID, utcStamp(s.At), s.Status, s.Actor, s.CommandID, s.Code}
}

func (d *actionPlanDialect) SelectByID(id string) (string, []any) {
	return `SELECT ` + actionPlanColumns + ` FROM action_plans WHERE id = ?`, []any{id}
}

func (d *actionPlanDialect) List(q database.ActionPlanQuery) (string, []any) {
	conds, args := []string{}, []any{}
	if q.ClusterID != "" {
		conds, args = append(conds, "cluster_id = ?"), append(args, q.ClusterID)
	}
	if q.IncidentID != "" {
		conds, args = append(conds, "incident_id = ?"), append(args, q.IncidentID)
	}
	if len(q.Statuses) > 0 {
		conds = append(conds, "status IN ("+strings.TrimSuffix(strings.Repeat("?,", len(q.Statuses)), ",")+")")
		for _, s := range q.Statuses {
			args = append(args, s)
		}
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	args = append(args, limit)
	return `SELECT ` + actionPlanColumns + ` FROM action_plans` + where + ` ORDER BY created_at DESC, id LIMIT ?`, args
}

func (d *actionPlanDialect) SelectSteps(planID string) (string, []any) {
	return `SELECT plan_id, seq, at, status, actor, command_id, code FROM action_plan_steps WHERE plan_id = ? ORDER BY seq`, []any{planID}
}

func (d *actionPlanDialect) UpdateFrom(p *database.ActionPlan, from string) (string, []any) {
	return `UPDATE action_plans SET status = ?, before_json = ?, reversible = ?, updated_at = ?, approved_by = ?, approved_at = ?
		WHERE id = ? AND status = ?`,
		[]any{p.Status, p.BeforeJSON, boolToInt(p.Reversible), utcStamp(p.UpdatedAt), p.ApprovedBy, optStamp(p.ApprovedAt), p.ID, from}
}

func (d *actionPlanDialect) CountActive(clusterID, targetKey string, statuses []string) (string, []any) {
	args := []any{clusterID, targetKey}
	for _, s := range statuses {
		args = append(args, s)
	}
	return `SELECT COUNT(*) FROM action_plans WHERE cluster_id = ? AND target_key = ? AND status IN (` +
		strings.TrimSuffix(strings.Repeat("?,", len(statuses)), ",") + `)`, args
}

// detachedBefore 不挂在事件上、已结束（状态不在 keep 里）、updated_at（结束那一步的时刻）早于截止的方案
func detachedBefore(before time.Time, keep []string) (string, []any) {
	args := []any{utcStamp(before)}
	for _, s := range keep {
		args = append(args, s)
	}
	cond := "incident_id = '' AND updated_at < ?"
	if len(keep) > 0 {
		cond += " AND status NOT IN (" + strings.TrimSuffix(strings.Repeat("?,", len(keep)), ",") + ")"
	}
	return cond, args
}

func (d *actionPlanDialect) DeleteDetachedBefore(before time.Time, keep []string) (string, string, []any) {
	cond, args := detachedBefore(before, keep)
	return "DELETE FROM action_plan_steps WHERE plan_id IN (SELECT id FROM action_plans WHERE " + cond + ")",
		"DELETE FROM action_plans WHERE " + cond, args
}

func (d *actionPlanDialect) ScanPlan(row interface{ Scan(...any) error }) (*database.ActionPlan, error) {
	p := &database.ActionPlan{}
	var reversible int
	var created, updated, approved string
	if err := row.Scan(&p.ID, &p.ClusterID, &p.IncidentID, &p.Source, &p.ReportID, &p.Title, &p.Rationale, &p.ChangeJSON, &p.BeforeJSON, &p.CriteriaJSON,
		&p.WatchSeconds, &reversible, &p.Status, &p.TargetKey, &created, &updated, &p.ApprovedBy, &approved); err != nil {
		return nil, err
	}
	p.Reversible = reversible != 0
	var err error
	if p.CreatedAt, err = time.Parse(time.RFC3339, created); err != nil {
		return nil, fmt.Errorf("方案 %s 的 created_at %q: %w", p.ID, created, err)
	}
	if p.UpdatedAt, err = time.Parse(time.RFC3339, updated); err != nil {
		return nil, fmt.Errorf("方案 %s 的 updated_at %q: %w", p.ID, updated, err)
	}
	if approved != "" {
		if p.ApprovedAt, err = time.Parse(time.RFC3339, approved); err != nil {
			return nil, fmt.Errorf("方案 %s 的 approved_at %q: %w", p.ID, approved, err)
		}
	}
	return p, nil
}

func (d *actionPlanDialect) ScanStep(rows *sql.Rows) (database.ActionPlanStep, error) {
	var s database.ActionPlanStep
	var at string
	if err := rows.Scan(&s.PlanID, &s.Seq, &at, &s.Status, &s.Actor, &s.CommandID, &s.Code); err != nil {
		return s, err
	}
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return s, fmt.Errorf("方案 %s 第 %d 步的时间 %q: %w", s.PlanID, s.Seq, at, err)
	}
	s.At = t
	return s, nil
}

// IsTargetBusy action_plans 上只有「同一对象一个进行中」这一个唯一索引（id 是主键，插入时不会撞）
func (d *actionPlanDialect) IsTargetBusy(err error) bool {
	return violatesUnique(err)
}
