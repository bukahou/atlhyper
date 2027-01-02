package mysql

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type machineDialect struct{ portable.MachineDialect }

// Machine 见 database.Dialect
func (d *Dialect) Machine() database.MachineDialect { return &machineDialect{} }

func (d *machineDialect) Insert(m *database.Machine, limit int) (string, []any) {
	return `INSERT INTO machines (id, cluster_id, name, token_hash, token_issued_at, sometimes_off, collect, created_by, created_at, installed)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ''
		FROM DUAL WHERE (SELECT COUNT(*) FROM machines WHERE cluster_id = ? AND revoked_at IS NULL) < ?
			AND NOT EXISTS (SELECT 1 FROM machines WHERE id = ? OR (revoked_at IS NULL AND (token_hash = ? OR (cluster_id = ? AND name = ?))))`,
		[]any{m.ID, m.ClusterID, m.Name, m.TokenHash, portable.UTCStamp(m.TokenIssuedAt), portable.BoolToInt(m.SometimesOff), m.Collect, m.CreatedBy, portable.UTCStamp(m.CreatedAt), m.ClusterID, limit, m.ID, m.TokenHash, m.ClusterID, m.Name}
}

func (d *machineDialect) InsertSilence(machineID, leadID string, startedAt time.Time) (string, []any) {
	return `INSERT INTO machine_silences (machine_id, lead_id, started_at) SELECT ?, ?, ?
		FROM DUAL WHERE NOT EXISTS (SELECT 1 FROM machine_silences WHERE machine_id = ? AND ended_at IS NULL)`, []any{machineID, leadID, portable.UTCStamp(startedAt), machineID}
}

func (d *machineDialect) TrimSilences(machineID string, keep int) (string, []any) {
	return `DELETE FROM machine_silences WHERE machine_id = ? AND id NOT IN
		(SELECT id FROM (SELECT id FROM machine_silences WHERE machine_id = ? ORDER BY id DESC LIMIT ?) kept)`, []any{machineID, machineID, keep}
}

var _ database.MachineDialect = (*machineDialect)(nil)
