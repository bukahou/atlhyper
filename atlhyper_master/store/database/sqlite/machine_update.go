package sqlite

import (
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

// MachineUpdate 见 database.Dialect
func (d *Dialect) MachineUpdate() database.MachineUpdateDialect { return &machineUpdateDialect{} }

type machineUpdateDialect struct{}

func (d *machineUpdateDialect) SelectLive() (string, []any) {
	return `SELECT u.machine_id, u.id, u.version, u.from_version, u.asked_by, u.asked_at, u.phase, u.phase_at, u.reason
		FROM machine_updates u JOIN machines m ON m.id = u.machine_id AND m.revoked_at IS NULL ORDER BY u.machine_id`, nil
}

func (d *machineUpdateDialect) ScanRow(rows *sql.Rows) (*database.MachineUpdate, error) {
	u, askedAt, phaseAt := &database.MachineUpdate{}, "", ""
	if err := rows.Scan(&u.MachineID, &u.ID, &u.Version, &u.From, &u.AskedBy, &askedAt, &u.Phase, &phaseAt, &u.Reason); err != nil {
		return nil, err
	}
	u.AskedAt, u.PhaseAt = portable.ParseStamp(askedAt), portable.ParseStamp(phaseAt)
	return u, nil
}

func (d *machineUpdateDialect) Upsert(u *database.MachineUpdate) (string, []any) {
	return `INSERT INTO machine_updates (machine_id, id, version, from_version, asked_by, asked_at, phase, phase_at, reason) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (machine_id) DO UPDATE SET id = excluded.id, version = excluded.version, from_version = excluded.from_version, asked_by = excluded.asked_by,
			asked_at = excluded.asked_at, phase = excluded.phase, phase_at = excluded.phase_at, reason = excluded.reason`,
		[]any{u.MachineID, u.ID, u.Version, u.From, u.AskedBy, portable.UTCStamp(u.AskedAt), u.Phase, portable.UTCStamp(u.PhaseAt), u.Reason}
}

func (d *machineUpdateDialect) Delete(machineID string) (string, []any) {
	return `DELETE FROM machine_updates WHERE machine_id = ?`, []any{machineID}
}

func (d *machineUpdateDialect) SelectAuto() (string, []any) {
	return `SELECT cluster_id FROM machine_auto_update ORDER BY cluster_id`, nil
}

func (d *machineUpdateDialect) ScanAuto(rows *sql.Rows) (*string, error) {
	var clusterID string
	err := rows.Scan(&clusterID)
	return &clusterID, err
}

func (d *machineUpdateDialect) UpdateAuto(clusterID string, on bool) (string, []any) {
	if on {
		return `INSERT INTO machine_auto_update (cluster_id) VALUES (?) ON CONFLICT DO NOTHING`, []any{clusterID}
	}
	return `DELETE FROM machine_auto_update WHERE cluster_id = ?`, []any{clusterID}
}

var _ database.MachineUpdateDialect = (*machineUpdateDialect)(nil)
