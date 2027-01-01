// atlhyper_master_v2/database/sqlite/audit.go
// SQLite AuditDialect 实现
package sqlite

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type auditDialect struct{}

func (d *auditDialect) Insert(log *database.AuditLog) (string, []any) {
	query := `INSERT INTO audit_logs (timestamp, user_id, username, role, source, action, resource, method, path,
		request_body, status_code, success, error_message, ip, user_agent, duration_ms, command_id, target, cluster_id, plan_gaps, folded_count)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	args := []any{
		utcStamp(log.Timestamp), log.UserID, log.Username, log.Role, log.Source,
		log.Action, log.Resource, log.Method, log.Path, log.RequestBody, log.StatusCode,
		log.Success, log.ErrorMessage, log.IP, log.UserAgent, log.DurationMs, log.CommandID, auditTargetJSON(log.Target), log.ClusterID, log.PlanGapsJSON, log.FoldedCount,
	}
	return query, args
}

// auditWhere 列表与总数共用的筛选条件（两处各写一份时，总数曾经漏掉了大半筛选）
// auditFrom 审计连指令历史（command_id 唯一）：列表带上下发指令的执行状态，「只看失败」按执行结果筛
const auditFrom = " FROM audit_logs a LEFT JOIN command_history h ON a.command_id != '' AND h.command_id = a.command_id"

func auditWhere(opts database.AuditQueryOpts) (string, []any) {
	where := " WHERE 1=1"
	args := []any{}
	if len(opts.Resources) > 0 {
		where += " AND a.resource IN (?" + strings.Repeat(", ?", len(opts.Resources)-1) + ")"
		for _, res := range opts.Resources {
			args = append(args, res)
		}
	}
	if opts.ClusterID != "" {
		if len(opts.AlsoGlobal) > 0 {
			where += " AND (a.cluster_id = ? OR (a.cluster_id = '' AND a.resource IN (?" + strings.Repeat(", ?", len(opts.AlsoGlobal)-1) + ")))"
			args = append(args, opts.ClusterID)
			for _, res := range opts.AlsoGlobal {
				args = append(args, res)
			}
		} else {
			where += " AND a.cluster_id = ?"
			args = append(args, opts.ClusterID)
		}
	}
	if opts.TargetName != "" {
		where += " AND CASE WHEN json_valid(a.target) THEN json_extract(a.target, '$.name') END = ?"
		args = append(args, opts.TargetName)
	}
	if opts.UserID > 0 {
		where += " AND a.user_id = ?"
		args = append(args, opts.UserID)
	}
	if opts.Source != "" {
		where += " AND a.source = ?"
		args = append(args, opts.Source)
	}
	if opts.Action != "" {
		where += " AND a.action = ?"
		args = append(args, opts.Action)
	}
	if actions := database.AuditActionsByKind[opts.Kind]; len(actions) > 0 {
		where += " AND a.action IN (?" + strings.Repeat(", ?", len(actions)-1) + ")"
		for _, a := range actions {
			args = append(args, a)
		}
	}
	// 「结果」按执行结果判：下发了指令的，指令失败、超时、已撤回或结果未知算不成功（请求本身被接受了也一样）
	if opts.Success != nil {
		if *opts.Success {
			where += " AND a.success = 1 AND COALESCE(h.status, '') NOT IN ('failed', 'timeout', 'unknown', 'revoked')"
		} else {
			where += " AND (a.success = 0 OR h.status IN ('failed', 'timeout', 'unknown', 'revoked'))"
		}
	}
	if !opts.Since.IsZero() {
		where += " AND a.timestamp >= ?"
		args = append(args, utcStamp(opts.Since))
	}
	if !opts.Until.IsZero() {
		where += " AND a.timestamp <= ?"
		args = append(args, utcStamp(opts.Until))
	}
	return where, args
}

func (d *auditDialect) List(opts database.AuditQueryOpts) (string, []any) {
	where, args := auditWhere(opts)
	query := "SELECT a.id, a.timestamp, a.user_id, a.username, a.role, a.source, a.action, a.resource, a.method, a.path, a.request_body, a.status_code, a.success, a.error_message, a.ip, a.user_agent, a.duration_ms, a.command_id, COALESCE(h.status, ''), a.target, a.cluster_id, a.plan_gaps, a.folded_count" +
		auditFrom + where + " ORDER BY a.timestamp DESC"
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
	return "SELECT COUNT(*)" + auditFrom + where, args
}

func (d *auditDialect) ScanRow(rows *sql.Rows) (*database.AuditLog, error) {
	log := &database.AuditLog{}
	var ts, target string
	err := rows.Scan(
		&log.ID, &ts, &log.UserID, &log.Username, &log.Role, &log.Source,
		&log.Action, &log.Resource, &log.Method, &log.Path, &log.RequestBody, &log.StatusCode,
		&log.Success, &log.ErrorMessage, &log.IP, &log.UserAgent, &log.DurationMs, &log.CommandID, &log.CommandStatus, &target, &log.ClusterID, &log.PlanGapsJSON, &log.FoldedCount,
	)
	if err != nil {
		return nil, err
	}
	if target != "" {
		var t database.AuditTarget
		if json.Unmarshal([]byte(target), &t) == nil {
			log.Target = &t
		}
	}
	log.Timestamp, _ = time.Parse(time.RFC3339, ts)
	return log, nil
}

func (d *auditDialect) DeleteBefore(before time.Time) (string, []any) {
	return "DELETE FROM audit_logs WHERE timestamp < ?", []any{utcStamp(before)}
}

// auditTargetJSON 对象存成 JSON（由结构体编码，不拼接）；没有对象存空串
func auditTargetJSON(t *database.AuditTarget) string {
	if t == nil {
		return ""
	}
	b, err := json.Marshal(t)
	if err != nil {
		return ""
	}
	return string(b)
}
