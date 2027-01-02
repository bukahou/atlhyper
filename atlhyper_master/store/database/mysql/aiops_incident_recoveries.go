package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

// 事件记下的服务恢复时刻（aiops_incident_recoveries）

func (d *aIOpsIncidentDialect) UpsertRecovery(rec *database.AIOpsIncidentRecovery) (string, []any) {
	return `INSERT INTO aiops_incident_recoveries (incident_id, at, basis) VALUES (?, ?, ?)
		ON DUPLICATE KEY UPDATE at = VALUES(at), basis = VALUES(basis)`,
		[]any{rec.IncidentID, portable.UTCStamp(rec.At), rec.Basis}
}
