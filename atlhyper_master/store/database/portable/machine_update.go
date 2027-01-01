package portable

import (
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

type MachineUpdateDialect struct{}

func (d *MachineUpdateDialect) SelectLive() (string, []any) {
	return `SELECT u.machine_id, u.id, u.version, u.from_version, u.asked_by, u.asked_at, u.phase, u.phase_at, u.reason
		FROM machine_updates u JOIN machines m ON m.id = u.machine_id AND m.revoked_at IS NULL ORDER BY u.machine_id`, nil
}

func (d *MachineUpdateDialect) ScanRow(rows *sql.Rows) (*database.MachineUpdate, error) {
	u, askedAt, phaseAt := &database.MachineUpdate{}, "", ""
	if err := rows.Scan(&u.MachineID, &u.ID, &u.Version, &u.From, &u.AskedBy, &askedAt, &u.Phase, &phaseAt, &u.Reason); err != nil {
		return nil, err
	}
	u.AskedAt, u.PhaseAt = ParseStamp(askedAt), ParseStamp(phaseAt)
	return u, nil
}

func (d *MachineUpdateDialect) Delete(machineID string) (string, []any) {
	return `DELETE FROM machine_updates WHERE machine_id = ?`, []any{machineID}
}

func (d *MachineUpdateDialect) SelectAuto() (string, []any) {
	return `SELECT cluster_id FROM machine_auto_update ORDER BY cluster_id`, nil
}

func (d *MachineUpdateDialect) ScanAuto(rows *sql.Rows) (*string, error) {
	var clusterID string
	err := rows.Scan(&clusterID)
	return &clusterID, err
}
