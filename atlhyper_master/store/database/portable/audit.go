// AuditDialect 里写法通用的语句
package portable

import (
	"database/sql"
	"encoding/json"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type AuditDialect struct{}

func (d *AuditDialect) Insert(log *database.AuditLog) (string, []any) {
	query := `INSERT INTO audit_logs (timestamp, user_id, username, role, source, action, resource, method, path,
		request_body, status_code, success, error_message, ip, user_agent, duration_ms, command_id, target, cluster_id, plan_gaps, folded_count)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	args := []any{
		UTCStamp(log.Timestamp), log.UserID, log.Username, log.Role, log.Source,
		log.Action, log.Resource, log.Method, log.Path, log.RequestBody, log.StatusCode,
		log.Success, log.ErrorMessage, log.IP, log.UserAgent, log.DurationMs, log.CommandID, auditTargetJSON(log.Target), log.ClusterID, log.PlanGapsJSON, log.FoldedCount,
	}
	return query, args
}

func (d *AuditDialect) ScanRow(rows *sql.Rows) (*database.AuditLog, error) {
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

func (d *AuditDialect) DeleteBefore(before time.Time) (string, []any) {
	return "DELETE FROM audit_logs WHERE timestamp < ?", []any{UTCStamp(before)}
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
