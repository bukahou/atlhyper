// atlhyper_master_v2/database/sqlite/audit.go
// SQLite AuditDialect 实现
package sqlite

import (
	"database/sql"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type auditDialect struct{}

func (d *auditDialect) Insert(log *database.AuditLog) (string, []any) {
	query := `INSERT INTO audit_logs (timestamp, user_id, username, role, source, action, resource, method, path,
		request_body, status_code, success, error_message, ip, user_agent, duration_ms, command_id)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	args := []any{
		utcStamp(log.Timestamp), log.UserID, log.Username, log.Role, log.Source,
		log.Action, log.Resource, log.Method, log.Path, log.RequestBody, log.StatusCode,
		log.Success, log.ErrorMessage, log.IP, log.UserAgent, log.DurationMs, log.CommandID,
	}
	return query, args
}

// auditWhere 列表与总数共用的筛选条件（两处各写一份时，总数曾经漏掉了大半筛选）
func auditWhere(opts database.AuditQueryOpts) (string, []any) {
	where := " WHERE 1=1"
	args := []any{}
	if opts.UserID > 0 {
		where += " AND user_id = ?"
		args = append(args, opts.UserID)
	}
	if opts.Source != "" {
		where += " AND source = ?"
		args = append(args, opts.Source)
	}
	if opts.Action != "" {
		where += " AND action = ?"
		args = append(args, opts.Action)
	}
	if actions := database.AuditActionsByKind[opts.Kind]; len(actions) > 0 {
		where += " AND action IN (?" + strings.Repeat(", ?", len(actions)-1) + ")"
		for _, a := range actions {
			args = append(args, a)
		}
	}
	if opts.Success != nil {
		where += " AND success = ?"
		args = append(args, *opts.Success)
	}
	if !opts.Since.IsZero() {
		where += " AND timestamp >= ?"
		args = append(args, utcStamp(opts.Since))
	}
	if !opts.Until.IsZero() {
		where += " AND timestamp <= ?"
		args = append(args, utcStamp(opts.Until))
	}
	return where, args
}

func (d *auditDialect) List(opts database.AuditQueryOpts) (string, []any) {
	where, args := auditWhere(opts)
	query := "SELECT id, timestamp, user_id, username, role, source, action, resource, method, path, request_body, status_code, success, error_message, ip, user_agent, duration_ms, command_id FROM audit_logs" +
		where + " ORDER BY timestamp DESC"
	if opts.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, opts.Limit)
	}
	if opts.Offset > 0 {
		query += " OFFSET ?"
		args = append(args, opts.Offset)
	}
	return query, args
}

func (d *auditDialect) Count(opts database.AuditQueryOpts) (string, []any) {
	where, args := auditWhere(opts)
	return "SELECT COUNT(*) FROM audit_logs" + where, args
}

func (d *auditDialect) ScanRow(rows *sql.Rows) (*database.AuditLog, error) {
	log := &database.AuditLog{}
	var ts string
	err := rows.Scan(
		&log.ID, &ts, &log.UserID, &log.Username, &log.Role, &log.Source,
		&log.Action, &log.Resource, &log.Method, &log.Path, &log.RequestBody, &log.StatusCode,
		&log.Success, &log.ErrorMessage, &log.IP, &log.UserAgent, &log.DurationMs, &log.CommandID,
	)
	if err != nil {
		return nil, err
	}
	log.Timestamp, _ = time.Parse(time.RFC3339, ts)
	return log, nil
}

func (d *auditDialect) DeleteBefore(before time.Time) (string, []any) {
	return "DELETE FROM audit_logs WHERE timestamp < ?", []any{utcStamp(before)}
}
