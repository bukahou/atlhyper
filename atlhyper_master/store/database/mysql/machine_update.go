package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type machineUpdateDialect struct{ portable.MachineUpdateDialect }

// MachineUpdate 见 database.Dialect
func (d *Dialect) MachineUpdate() database.MachineUpdateDialect { return &machineUpdateDialect{} }

func (d *machineUpdateDialect) Upsert(u *database.MachineUpdate) (string, []any) {
	return `INSERT INTO machine_updates (machine_id, id, version, from_version, asked_by, asked_at, phase, phase_at, reason) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE id = VALUES(id), version = VALUES(version), from_version = VALUES(from_version), asked_by = VALUES(asked_by),
			asked_at = VALUES(asked_at), phase = VALUES(phase), phase_at = VALUES(phase_at), reason = VALUES(reason)`,
		[]any{u.MachineID, u.ID, u.Version, u.From, u.AskedBy, portable.UTCStamp(u.AskedAt), u.Phase, portable.UTCStamp(u.PhaseAt), u.Reason}
}

func (d *machineUpdateDialect) UpdateAuto(clusterID string, on bool) (string, []any) {
	if on {
		return `INSERT INTO machine_auto_update (cluster_id) VALUES (?) ON DUPLICATE KEY UPDATE cluster_id = VALUES(cluster_id)`, []any{clusterID}
	}
	return `DELETE FROM machine_auto_update WHERE cluster_id = ?`, []any{clusterID}
}

var _ database.MachineUpdateDialect = (*machineUpdateDialect)(nil)
