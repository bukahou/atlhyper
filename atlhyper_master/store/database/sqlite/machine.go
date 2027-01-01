package sqlite

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type machineDialect struct{ portable.MachineDialect }

// Machine 见 database.Dialect
func (d *Dialect) Machine() database.MachineDialect { return &machineDialect{} }

func (d *machineDialect) Insert(m *database.Machine, limit int) (string, []any) {
	return `INSERT INTO machines (id, cluster_id, name, token_hash, token_issued_at, sometimes_off, collect, created_by, created_at)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?
		WHERE (SELECT COUNT(*) FROM machines WHERE cluster_id = ? AND revoked_at IS NULL) < ?
		ON CONFLICT DO NOTHING`,
		[]any{m.ID, m.ClusterID, m.Name, m.TokenHash, portable.UTCStamp(m.TokenIssuedAt), portable.BoolToInt(m.SometimesOff), m.Collect, m.CreatedBy, portable.UTCStamp(m.CreatedAt), m.ClusterID, limit}
}

func (d *machineDialect) InsertSilence(machineID, leadID string, startedAt time.Time) (string, []any) {
	return `INSERT INTO machine_silences (machine_id, lead_id, started_at) VALUES (?, ?, ?)
		ON CONFLICT (machine_id) WHERE ended_at IS NULL DO NOTHING`, []any{machineID, leadID, portable.UTCStamp(startedAt)}
}

func (d *machineDialect) TrimSilences(machineID string, keep int) (string, []any) {
	return `DELETE FROM machine_silences WHERE machine_id = ? AND id NOT IN
		(SELECT id FROM machine_silences WHERE machine_id = ? ORDER BY id DESC LIMIT ?)`, []any{machineID, machineID, keep}
}

var _ database.MachineDialect = (*machineDialect)(nil)
