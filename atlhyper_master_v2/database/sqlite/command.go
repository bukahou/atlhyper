// atlhyper_master_v2/database/sqlite/command.go
// SQLite CommandDialect 实现
package sqlite

import (
	"database/sql"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/model_v3/command"
)

type commandDialect struct{}

func (d *commandDialect) Insert(cmd *database.CommandHistory) (string, []any) {
	query := `INSERT INTO command_history (command_id, cluster_id, source, user_id, issuer, action,
		target_kind, target_namespace, target_name, params, status, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	args := []any{
		cmd.CommandID, cmd.ClusterID, cmd.Source, cmd.UserID, cmd.Issuer, cmd.Action,
		cmd.TargetKind, cmd.TargetNamespace, cmd.TargetName, cmd.Params, cmd.Status,
		utcStamp(cmd.CreatedAt),
	}
	return query, args
}

func (d *commandDialect) UpdateFrom(cmd *database.CommandHistory, from []string) (string, []any) {
	var startedAt, finishedAt *string
	if cmd.StartedAt != nil {
		s := utcStamp(*cmd.StartedAt)
		startedAt = &s
	}
	if cmd.FinishedAt != nil {
		f := utcStamp(*cmd.FinishedAt)
		finishedAt = &f
	}
	in, statuses := inList(from)
	query := `UPDATE command_history SET status = ?, result = ?, error_message = ?,
		started_at = ?, finished_at = ?, duration_ms = ? WHERE command_id = ? AND status IN (` + in + `)`
	args := []any{cmd.Status, cmd.Result, cmd.ErrorMessage, startedAt, finishedAt, cmd.DurationMs, cmd.CommandID}
	return query, append(args, statuses...)
}

func (d *commandDialect) Claim(cmdID string, at time.Time) (string, []any) {
	return `UPDATE command_history SET status = ?, started_at = ? WHERE command_id = ? AND status = ?`,
		[]any{command.StatusRunning, utcStamp(at), cmdID, command.StatusPending}
}

func (d *commandDialect) KeepConflict(cmdID, resultJSON string, at time.Time) (string, []any) {
	return `UPDATE command_history SET conflict_result = ?, conflict_at = ? WHERE command_id = ? AND conflict_result = ''`,
		[]any{resultJSON, utcStamp(at), cmdID}
}

func (d *commandDialect) Revoke(cmdID, reason string, at time.Time) (string, []any) {
	return `UPDATE command_history SET status = ?, error_message = ?, finished_at = ? WHERE command_id = ? AND status = ?`,
		[]any{command.StatusRevoked, reason, utcStamp(at), cmdID, command.StatusPending}
}

func (d *commandDialect) DeleteBefore(before time.Time, keepPlanStatuses []string) (string, []any) {
	query, args := "DELETE FROM command_history WHERE created_at < ?", []any{utcStamp(before)}
	if len(keepPlanStatuses) == 0 {
		return query, args
	}
	for _, st := range keepPlanStatuses {
		args = append(args, st)
	}
	return query + ` AND command_id NOT IN (SELECT s.command_id FROM action_plan_steps s JOIN action_plans p ON p.id = s.plan_id
		WHERE s.command_id != '' AND (p.needs_verification != '' OR p.status IN (` + strings.TrimSuffix(strings.Repeat("?,", len(keepPlanStatuses)), ",") + `)))`, args
}

func (d *commandDialect) SelectByCommandID(cmdID string) (string, []any) {
	return "SELECT id, command_id, cluster_id, source, user_id, issuer, action, target_kind, target_namespace, target_name, params, status, result, error_message, created_at, started_at, finished_at, duration_ms, conflict_result, conflict_at FROM command_history WHERE command_id = ?", []any{cmdID}
}

func (d *commandDialect) SelectByCluster(clusterID string, limit, offset int) (string, []any) {
	return "SELECT id, command_id, cluster_id, source, user_id, issuer, action, target_kind, target_namespace, target_name, params, status, result, error_message, created_at, started_at, finished_at, duration_ms, conflict_result, conflict_at FROM command_history WHERE cluster_id = ? ORDER BY created_at DESC LIMIT ? OFFSET ?",
		[]any{clusterID, limit, offset}
}

func (d *commandDialect) ScanRow(rows *sql.Rows) (*database.CommandHistory, error) {
	cmd := &database.CommandHistory{}
	var createdAt string
	var startedAt, finishedAt sql.NullString
	// 可空字段使用 sql.NullString
	var source, targetKind, targetNamespace, targetName sql.NullString
	var params, result, errorMessage sql.NullString
	var durationMs sql.NullInt64
	var conflictAt string

	err := rows.Scan(
		&cmd.ID, &cmd.CommandID, &cmd.ClusterID, &source, &cmd.UserID, &cmd.Issuer, &cmd.Action,
		&targetKind, &targetNamespace, &targetName, &params, &cmd.Status,
		&result, &errorMessage, &createdAt, &startedAt, &finishedAt, &durationMs, &cmd.ConflictResult, &conflictAt,
	)
	if err != nil {
		return nil, err
	}

	// 转换可空字段
	cmd.Source = source.String
	cmd.TargetKind = targetKind.String
	cmd.TargetNamespace = targetNamespace.String
	cmd.TargetName = targetName.String
	cmd.Params = params.String
	cmd.Result = result.String
	cmd.ErrorMessage = errorMessage.String
	cmd.DurationMs = durationMs.Int64

	cmd.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
	if startedAt.Valid {
		t, _ := time.Parse(time.RFC3339, startedAt.String)
		cmd.StartedAt = &t
	}
	if finishedAt.Valid {
		t, _ := time.Parse(time.RFC3339, finishedAt.String)
		cmd.FinishedAt = &t
	}
	if t, err := time.Parse(time.RFC3339, conflictAt); err == nil {
		cmd.ConflictAt = &t
	}
	return cmd, nil
}

// buildWhereClause 构建 WHERE 子句
func (d *commandDialect) buildWhereClause(opts database.CommandQueryOpts) (string, []any) {
	var conditions []string
	var args []any

	if opts.ClusterID != "" {
		conditions = append(conditions, "cluster_id = ?")
		args = append(args, opts.ClusterID)
	}
	if opts.Source != "" {
		conditions = append(conditions, "source = ?")
		args = append(args, opts.Source)
	}
	if opts.Status != "" {
		conditions = append(conditions, "status = ?")
		args = append(args, opts.Status)
	}
	if opts.Action != "" {
		conditions = append(conditions, "action = ?")
		args = append(args, opts.Action)
	}
	if opts.Search != "" {
		conditions = append(conditions, "target_name LIKE ?")
		args = append(args, "%"+opts.Search+"%")
	}
	if opts.TargetKind != "" {
		conditions = append(conditions, "LOWER(target_kind) = LOWER(?)")
		args = append(args, opts.TargetKind)
	}
	if opts.TargetNamespace != "" {
		conditions = append(conditions, "target_namespace = ?")
		args = append(args, opts.TargetNamespace)
	}
	if opts.TargetName != "" {
		conditions = append(conditions, "target_name = ?")
		args = append(args, opts.TargetName)
	}
	if len(opts.Actions) > 0 {
		conditions = append(conditions, "action IN ("+strings.TrimSuffix(strings.Repeat("?,", len(opts.Actions)), ",")+")")
		for _, a := range opts.Actions {
			args = append(args, a)
		}
	}
	if !opts.Since.IsZero() {
		conditions = append(conditions, "created_at >= ?")
		args = append(args, utcStamp(opts.Since))
	}
	if !opts.Until.IsZero() {
		conditions = append(conditions, "created_at < ?")
		args = append(args, utcStamp(opts.Until))
	}

	if len(conditions) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conditions, " AND "), args
}

func (d *commandDialect) SelectWithOpts(opts database.CommandQueryOpts) (string, []any) {
	whereClause, args := d.buildWhereClause(opts)
	query := `SELECT id, command_id, cluster_id, source, user_id, issuer, action, target_kind,
		target_namespace, target_name, params, status, result, error_message,
		created_at, started_at, finished_at, duration_ms, conflict_result, conflict_at
		FROM command_history` + whereClause + ` ORDER BY created_at DESC LIMIT ? OFFSET ?`
	args = append(args, opts.Limit, opts.Offset)
	return query, args
}

func (d *commandDialect) CountWithOpts(opts database.CommandQueryOpts) (string, []any) {
	whereClause, args := d.buildWhereClause(opts)
	query := `SELECT COUNT(*) FROM command_history` + whereClause
	return query, args
}

var _ database.CommandDialect = (*commandDialect)(nil)
