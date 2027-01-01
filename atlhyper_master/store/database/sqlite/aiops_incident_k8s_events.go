package sqlite

import (
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

// 事件成员的 K8s 事件（aiops_incident_k8s_events）
const k8sEventCols = `incident_id, involved_kind, namespace, name, type, reason, message, message_hash, first_at, last_at, count`

// UpsertK8sEvent 同一条（对象、原因、消息类别）一行，文字留先记下的那条：首次取早，最近与次数取大（次数是 K8s 记的累计数，不相加），类型取最近写的。
// 这起事件已有 limit 行、且这一条还没有时不插入；已有的照常更新
func (d *aIOpsIncidentDialect) UpsertK8sEvent(ev *database.AIOpsIncidentK8sEvent, limit int) (string, []any) {
	return `INSERT INTO aiops_incident_k8s_events (` + k8sEventCols + `) SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
		WHERE (SELECT COUNT(*) FROM aiops_incident_k8s_events WHERE incident_id = ?) < ?
			OR EXISTS (SELECT 1 FROM aiops_incident_k8s_events WHERE incident_id = ? AND involved_kind = ? AND namespace = ? AND name = ? AND reason = ? AND message_hash = ?)
		ON CONFLICT(incident_id, involved_kind, namespace, name, reason, message_hash) DO UPDATE SET
			type = excluded.type,
			first_at = MIN(first_at, excluded.first_at),
			last_at = MAX(last_at, excluded.last_at),
			count = MAX(count, excluded.count)`,
		[]any{ev.IncidentID, ev.InvolvedKind, ev.Namespace, ev.Name, ev.Type, ev.Reason, ev.Message, ev.MessageHash,
			portable.UTCStamp(ev.FirstAt), portable.UTCStamp(ev.LastAt), ev.Count,
			ev.IncidentID, limit, ev.IncidentID, ev.InvolvedKind, ev.Namespace, ev.Name, ev.Reason, ev.MessageHash}
}

func (d *aIOpsIncidentDialect) SelectK8sEvents(incidentID string) (string, []any) {
	return `SELECT ` + k8sEventCols + ` FROM aiops_incident_k8s_events WHERE incident_id = ?
		ORDER BY last_at DESC, involved_kind, namespace, name, reason, message_hash`, []any{incidentID}
}

func (d *aIOpsIncidentDialect) ScanK8sEvent(rows *sql.Rows) (*database.AIOpsIncidentK8sEvent, error) {
	ev := &database.AIOpsIncidentK8sEvent{}
	var firstAt, lastAt string
	if err := rows.Scan(&ev.IncidentID, &ev.InvolvedKind, &ev.Namespace, &ev.Name, &ev.Type, &ev.Reason, &ev.Message, &ev.MessageHash,
		&firstAt, &lastAt, &ev.Count); err != nil {
		return nil, err
	}
	ev.FirstAt, ev.LastAt = portable.ParseStamp(firstAt), portable.ParseStamp(lastAt)
	return ev, nil
}
