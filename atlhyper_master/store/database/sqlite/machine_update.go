package sqlite

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type machineUpdateDialect struct{ portable.MachineUpdateDialect }

// MachineUpdate 见 database.Dialect
func (d *Dialect) MachineUpdate() database.MachineUpdateDialect { return &machineUpdateDialect{} }

func (d *machineUpdateDialect) Upsert(u *database.MachineUpdate) (string, []any) {
	return `INSERT INTO machine_updates (machine_id, id, version, from_version, asked_by, asked_at, phase, phase_at, reason) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (machine_id) DO UPDATE SET id = excluded.id, version = excluded.version, from_version = excluded.from_version, asked_by = excluded.asked_by,
			asked_at = excluded.asked_at, phase = excluded.phase, phase_at = excluded.phase_at, reason = excluded.reason`,
		[]any{u.MachineID, u.ID, u.Version, u.From, u.AskedBy, portable.UTCStamp(u.AskedAt), u.Phase, portable.UTCStamp(u.PhaseAt), u.Reason}
}

func (d *machineUpdateDialect) UpdateAuto(clusterID string, on bool) (string, []any) {
	if on {
		return `INSERT INTO machine_auto_update (cluster_id) VALUES (?) ON CONFLICT DO NOTHING`, []any{clusterID}
	}
	return `DELETE FROM machine_auto_update WHERE cluster_id = ?`, []any{clusterID}
}

var _ database.MachineUpdateDialect = (*machineUpdateDialect)(nil)
