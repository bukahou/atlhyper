package sqlite

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type actionPlanDialect struct{}

const actionPlanColumns = `id, cluster_id, incident_id, source, report_id, title, rationale, change_json, before_json, criteria_json, criteria_note,
	watch_seconds, reversible, status, target_key, created_at, updated_at, approved_by, approved_at, reason_json, approval_gaps, target_uid, target_created_at, after_rollback, needs_verification, evidence_json`

func optStamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return utcStamp(t)
}

const actionPlanPlaceholders = `?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?`

func actionPlanValues(p *database.ActionPlan) []any {
	return []any{p.ID, p.ClusterID, p.IncidentID, p.Source, p.ReportID, p.Title, p.Rationale, p.ChangeJSON, p.BeforeJSON, p.CriteriaJSON, p.CriteriaNote,
		p.WatchSeconds, boolToInt(p.Reversible), p.Status, p.TargetKey, utcStamp(p.CreatedAt), utcStamp(p.UpdatedAt), p.ApprovedBy, optStamp(p.ApprovedAt), p.ReasonJSON,
		p.ApprovalGapsJSON, p.TargetUID, optStamp(p.TargetCreatedAt), p.AfterRollback, p.NeedsVerification, p.EvidenceJSON}
}

func (d *actionPlanDialect) Insert(p *database.ActionPlan) (string, []any) {
	return `INSERT INTO action_plans (` + actionPlanColumns + `) VALUES (` + actionPlanPlaceholders + `)`, actionPlanValues(p)
}

// openSame 与 p 同一集群、来源、对象、状态在 open 里的方案
func openSame(p *database.ActionPlan, open []string) (string, []any) {
	in, statuses := inList(open)
	return ` FROM action_plans WHERE cluster_id = ? AND source = ? AND target_key = ? AND status IN (` + in + `)`,
		append([]any{p.ClusterID, p.Source, p.TargetKey}, statuses...)
}

func (d *actionPlanDialect) InsertUnlessOpen(p *database.ActionPlan, open []string) (string, []any) {
	same, args := openSame(p, open)
	return `INSERT INTO action_plans (` + actionPlanColumns + `) SELECT ` + actionPlanPlaceholders + ` WHERE NOT EXISTS (SELECT 1` + same + `)`,
		append(actionPlanValues(p), args...)
}

func (d *actionPlanDialect) SelectOpenSame(p *database.ActionPlan, open []string) (string, []any) {
	same, args := openSame(p, open)
	return `SELECT id` + same + ` ORDER BY created_at DESC, id LIMIT 1`, args
}

// inList IN (…) 里的占位符与参数
func inList[T any](values []T) (string, []any) {
	args := make([]any, len(values))
	for i, v := range values {
		args[i] = v
	}
	return strings.TrimSuffix(strings.Repeat("?,", len(values)), ","), args
}

func (d *actionPlanDialect) InsertStep(s database.ActionPlanStep) (string, []any) {
	return `INSERT INTO action_plan_steps (plan_id, seq, at, status, actor, command_id, code, confirmed_by, unmet, detail)
		VALUES (?, (SELECT COALESCE(MAX(seq), 0) + 1 FROM action_plan_steps WHERE plan_id = ?), ?, ?, ?, ?, ?, ?, ?, ?)`,
		[]any{s.PlanID, s.PlanID, utcStamp(s.At), s.Status, s.Actor, s.CommandID, s.Code, s.ConfirmedBy, s.UnmetJSON, s.DetailJSON}
}

func (d *actionPlanDialect) SelectByID(id string) (string, []any) {
	return `SELECT ` + actionPlanColumns + ` FROM action_plans WHERE id = ?`, []any{id}
}

// planWhere 列表与计数共用的条件
func planWhere(q database.ActionPlanQuery) (string, []any) {
	conds, args := []string{}, []any{}
	eq := func(column, value string) {
		if value != "" {
			conds, args = append(conds, column+" = ?"), append(args, value)
		}
	}
	in := func(cond string, values []string) {
		if len(values) > 0 {
			list, more := inList(values)
			conds, args = append(conds, cond+" ("+list+")"), append(args, more...)
		}
	}
	eq("cluster_id", q.ClusterID)
	eq("incident_id", q.IncidentID)
	eq("source", q.Source)
	eq("target_key", q.TargetKey)
	eq("after_rollback", q.AfterRollback)
	if q.ToVerify {
		conds = append(conds, "needs_verification != ''")
	}
	in("incident_id IN", q.IncidentIDs)
	in("status IN", q.Statuses)
	in("status NOT IN", q.NotStatuses)
	if len(q.ReportIDs) > 0 {
		list, more := inList(q.ReportIDs)
		conds, args = append(conds, "report_id IN ("+list+")"), append(args, more...)
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

func (d *actionPlanDialect) List(q database.ActionPlanQuery) (string, []any) {
	where, args := planWhere(q)
	query := `SELECT ` + actionPlanColumns + ` FROM action_plans` + where + ` ORDER BY created_at DESC, id`
	if q.Limit > 0 {
		query, args = query+` LIMIT ?`, append(args, q.Limit)
	}
	return query, args
}

func (d *actionPlanDialect) Count(q database.ActionPlanQuery) (string, []any) {
	where, args := planWhere(q)
	return `SELECT COUNT(*) FROM action_plans` + where, args
}

func (d *actionPlanDialect) Leftovers(q database.ActionPlanLeftoverQuery) (string, []any) {
	until, args := "", []any{q.ClusterID, q.IncidentID, q.Subject, q.Subject, q.Code, utcStamp(q.Since)}
	if !q.Until.IsZero() {
		until, args = " AND at <= ?", append(args, utcStamp(q.Until))
	}
	return `SELECT ` + actionPlanColumns + ` FROM action_plans WHERE cluster_id = ? AND incident_id NOT IN ('', ?)
		AND (target_key = ? OR incident_id IN (SELECT id FROM aiops_incidents WHERE subject = ?))
		AND id IN (SELECT plan_id FROM action_plan_steps WHERE code = ? AND at >= ?` + until + `)
		ORDER BY updated_at DESC, id LIMIT ?`, append(args, q.Limit)
}

func (d *actionPlanDialect) SelectSteps(planID string) (string, []any) {
	return `SELECT plan_id, seq, at, status, actor, command_id, code, confirmed_by, unmet, detail FROM action_plan_steps WHERE plan_id = ? ORDER BY seq`, []any{planID}
}

func (d *actionPlanDialect) UpdateFrom(p *database.ActionPlan, from string) (string, []any) {
	return `UPDATE action_plans SET status = ?, before_json = ?, reversible = ?, updated_at = ?, approved_by = ?, approved_at = ?, approval_gaps = ?,
		target_uid = ?, target_created_at = ?, after_rollback = ? WHERE id = ? AND status = ?`,
		[]any{p.Status, p.BeforeJSON, boolToInt(p.Reversible), utcStamp(p.UpdatedAt), p.ApprovedBy, optStamp(p.ApprovedAt), p.ApprovalGapsJSON,
			p.TargetUID, optStamp(p.TargetCreatedAt), p.AfterRollback, p.ID, from}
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
		cond, condArgs := d.PreviousUnverified(p)
		q, args = q+" AND NOT ("+cond+")", append(args, condArgs...)
	}
	return q, args
}

func (d *actionPlanDialect) PreviousUnverified(p *database.ActionPlan) (string, []any) {
	return `SELECT EXISTS (SELECT 1 FROM action_plans WHERE cluster_id = ? AND target_key = ? AND needs_verification != '' AND id != ?)`, []any{p.ClusterID, p.TargetKey, p.ID}
}

func (d *actionPlanDialect) IncidentMoved(want database.ActionPlanIncident) (string, []any) {
	args := []any{want.ID, want.Recurrence}
	for _, st := range want.States {
		args = append(args, st)
	}
	return `SELECT EXISTS (SELECT 1 FROM aiops_incidents WHERE id = ? AND NOT (resolved_at IS NULL AND recurrence = ? AND state IN (` +
		strings.TrimSuffix(strings.Repeat("?,", len(want.States)), ",") + `)))`, args
}

func (d *actionPlanDialect) NewerReport(reportID int64, role string) (string, []any) {
	return `SELECT EXISTS (SELECT 1 FROM ai_reports src JOIN ai_reports newer ON newer.incident_id = src.incident_id
		WHERE src.id = ? AND src.incident_id != '' AND newer.role = ? AND newer.outdated = '' AND (newer.created_at, newer.id) > (src.created_at, src.id))`, []any{reportID, role}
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
	cond := "incident_id = '' AND updated_at < ? AND needs_verification = ''"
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

func (d *actionPlanDialect) StepsBetween(q database.ActionPlanStepQuery) (string, string, []any) {
	conds := []string{"p.cluster_id = ?", "s.at >= ?", "s.at < ?"}
	args := []any{q.ClusterID, utcStamp(q.Since), utcStamp(q.Until)}
	if q.TargetKey != "" {
		conds, args = append(conds, "p.target_key = ?"), append(args, q.TargetKey)
	}
	if len(q.Statuses) > 0 {
		conds = append(conds, "s.status IN ("+strings.TrimSuffix(strings.Repeat("?,", len(q.Statuses)), ",")+")")
		for _, st := range q.Statuses {
			args = append(args, st)
		}
	}
	from := ` FROM action_plan_steps s JOIN action_plans p ON p.id = s.plan_id WHERE ` + strings.Join(conds, " AND ")
	return `SELECT s.plan_id, s.seq, s.at, s.status, s.actor, s.command_id, s.code, p.target_key, p.change_json, p.approved_by` + from +
			` ORDER BY s.at DESC, s.plan_id, s.seq DESC LIMIT ?`,
		`SELECT COUNT(*)` + from, args
}

func (d *actionPlanDialect) SelectPlanCommandIDs(commandIDs []string) (string, []any) {
	args := make([]any, len(commandIDs))
	for i, id := range commandIDs {
		args[i] = id
	}
	return `SELECT DISTINCT command_id FROM action_plan_steps WHERE command_id IN (` +
		strings.TrimSuffix(strings.Repeat("?,", len(commandIDs)), ",") + `)`, args
}

func (d *actionPlanDialect) SelectByCommand(cmdID string) (string, []any) {
	return `SELECT ` + actionPlanColumns + ` FROM action_plans WHERE id = (SELECT plan_id FROM action_plan_steps WHERE command_id = ? LIMIT 1)`, []any{cmdID}
}

func (d *actionPlanDialect) MarkNeedsVerification(planID, reason string) (string, []any) {
	return `UPDATE action_plans SET needs_verification = ? WHERE id = ? AND needs_verification = ''`, []any{reason, planID}
}

func (d *actionPlanDialect) ClearNeedsVerification(p *database.ActionPlan) (string, []any) {
	return `UPDATE action_plans SET needs_verification = '' WHERE id = ? AND status = ? AND needs_verification = ? AND needs_verification != ''`, []any{p.ID, p.Status, p.NeedsVerification}
}

func (d *actionPlanDialect) ScanStepRow(rows *sql.Rows) (database.ActionPlanStepRow, error) {
	var r database.ActionPlanStepRow
	var at string
	if err := rows.Scan(&r.PlanID, &r.Seq, &at, &r.Status, &r.Actor, &r.CommandID, &r.Code, &r.TargetKey, &r.ChangeJSON, &r.ApprovedBy); err != nil {
		return r, err
	}
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return r, fmt.Errorf("方案 %s 第 %d 步的时间 %q: %w", r.PlanID, r.Seq, at, err)
	}
	r.At = t
	return r, nil
}

func (d *actionPlanDialect) ScanPlan(row interface{ Scan(...any) error }) (*database.ActionPlan, error) {
	p := &database.ActionPlan{}
	var reversible int
	var created, updated, approved, targetCreated string
	if err := row.Scan(&p.ID, &p.ClusterID, &p.IncidentID, &p.Source, &p.ReportID, &p.Title, &p.Rationale, &p.ChangeJSON, &p.BeforeJSON, &p.CriteriaJSON, &p.CriteriaNote,
		&p.WatchSeconds, &reversible, &p.Status, &p.TargetKey, &created, &updated, &p.ApprovedBy, &approved, &p.ReasonJSON, &p.ApprovalGapsJSON,
		&p.TargetUID, &targetCreated, &p.AfterRollback, &p.NeedsVerification, &p.EvidenceJSON); err != nil {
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
	if targetCreated != "" {
		if p.TargetCreatedAt, err = time.Parse(time.RFC3339, targetCreated); err != nil {
			return nil, fmt.Errorf("方案 %s 的 target_created_at %q: %w", p.ID, targetCreated, err)
		}
	}
	return p, nil
}

func (d *actionPlanDialect) ScanStep(rows *sql.Rows) (database.ActionPlanStep, error) {
	var s database.ActionPlanStep
	var at string
	if err := rows.Scan(&s.PlanID, &s.Seq, &at, &s.Status, &s.Actor, &s.CommandID, &s.Code, &s.ConfirmedBy, &s.UnmetJSON, &s.DetailJSON); err != nil {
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
