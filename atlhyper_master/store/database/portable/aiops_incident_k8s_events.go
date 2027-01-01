package portable

import (
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

// 事件成员的 K8s 事件（aiops_incident_k8s_events）
const K8sEventCols = `incident_id, involved_kind, namespace, name, type, reason, message, message_hash, first_at, last_at, count`

func (d *AIOpsIncidentDialect) SelectK8sEvents(incidentID string) (string, []any) {
	return `SELECT ` + K8sEventCols + ` FROM aiops_incident_k8s_events WHERE incident_id = ?
		ORDER BY last_at DESC, involved_kind, namespace, name, reason, message_hash`, []any{incidentID}
}

func (d *AIOpsIncidentDialect) ScanK8sEvent(rows *sql.Rows) (*database.AIOpsIncidentK8sEvent, error) {
	ev := &database.AIOpsIncidentK8sEvent{}
	var firstAt, lastAt string
	if err := rows.Scan(&ev.IncidentID, &ev.InvolvedKind, &ev.Namespace, &ev.Name, &ev.Type, &ev.Reason, &ev.Message, &ev.MessageHash,
		&firstAt, &lastAt, &ev.Count); err != nil {
		return nil, err
	}
	ev.FirstAt, ev.LastAt = ParseStamp(firstAt), ParseStamp(lastAt)
	return ev, nil
}
