package sqlite

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

// 事件记下的服务恢复时刻（aiops_incident_recoveries）

func (d *aIOpsIncidentDialect) UpsertRecovery(rec *database.AIOpsIncidentRecovery) (string, []any) {
	return `INSERT INTO aiops_incident_recoveries (incident_id, at, basis) VALUES (?, ?, ?)
		ON CONFLICT(incident_id) DO UPDATE SET at = excluded.at, basis = excluded.basis`,
		[]any{rec.IncidentID, portable.UTCStamp(rec.At), rec.Basis}
}

func (d *aIOpsIncidentDialect) DeleteRecovery(incidentID string) (string, []any) {
	return `DELETE FROM aiops_incident_recoveries WHERE incident_id = ?`, []any{incidentID}
}

func (d *aIOpsIncidentDialect) SelectRecovery(incidentID string) (string, []any) {
	return `SELECT at, basis FROM aiops_incident_recoveries WHERE incident_id = ?`, []any{incidentID}
}
