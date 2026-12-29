package sqlite

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

// Machine 见 database.Dialect
func (d *Dialect) Machine() database.MachineDialect { return &machineDialect{} }

type machineDialect struct{}

func (d *machineDialect) Insert(m *database.Machine, limit int) (string, []any) {
	return `INSERT INTO machines (id, cluster_id, name, token_hash, token_issued_at, sometimes_off, created_by, created_at)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?
		WHERE (SELECT COUNT(*) FROM machines WHERE cluster_id = ? AND revoked_at IS NULL) < ?
		ON CONFLICT DO NOTHING`,
		[]any{m.ID, m.ClusterID, m.Name, m.TokenHash, utcStamp(m.TokenIssuedAt), boolToInt(m.SometimesOff), m.CreatedBy, utcStamp(m.CreatedAt), m.ClusterID, limit}
}

func (d *machineDialect) CountByName(clusterID, name string) (string, []any) {
	return `SELECT COUNT(*) FROM machines WHERE cluster_id = ? AND name = ? AND revoked_at IS NULL`, []any{clusterID, name}
}

func (d *machineDialect) SelectLive() (string, []any) {
	return `SELECT id, cluster_id, name, token_hash, token_issued_at, sometimes_off, created_by, created_at, last_seen_at
		FROM machines WHERE revoked_at IS NULL ORDER BY cluster_id, name`, nil
}

func (d *machineDialect) ScanRow(rows *sql.Rows) (*database.Machine, error) {
	m := &database.Machine{}
	var issuedAt, createdAt string
	var seenAt sql.NullString
	if err := rows.Scan(&m.ID, &m.ClusterID, &m.Name, &m.TokenHash, &issuedAt, &m.SometimesOff, &m.CreatedBy, &createdAt, &seenAt); err != nil {
		return nil, err
	}
	m.TokenIssuedAt, m.CreatedAt, m.LastSeenAt = parseStamp(issuedAt), parseStamp(createdAt), parseNullableStamp(seenAt)
	return m, nil
}

func (d *machineDialect) UpdateSometimesOff(id string, sometimesOff bool) (string, []any) {
	return `UPDATE machines SET sometimes_off = ? WHERE id = ? AND revoked_at IS NULL`, []any{boolToInt(sometimesOff), id}
}

func (d *machineDialect) UpdateToken(id, tokenHash string, issuedAt time.Time) (string, []any) {
	return `UPDATE machines SET token_hash = ?, token_issued_at = ? WHERE id = ? AND revoked_at IS NULL`, []any{tokenHash, utcStamp(issuedAt), id}
}

func (d *machineDialect) Revoke(id string, at time.Time) (string, []any) {
	return `UPDATE machines SET token_hash = '', revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, []any{utcStamp(at), id}
}

func (d *machineDialect) UpdateSeen(id string, at time.Time) (string, []any) {
	return `UPDATE machines SET last_seen_at = ? WHERE id = ? AND revoked_at IS NULL`, []any{utcStamp(at), id}
}

func (d *machineDialect) InsertSilence(machineID string, startedAt time.Time) (string, []any) {
	return `INSERT INTO machine_silences (machine_id, started_at) VALUES (?, ?)
		ON CONFLICT (machine_id) WHERE ended_at IS NULL DO NOTHING`, []any{machineID, utcStamp(startedAt)}
}

func (d *machineDialect) TrimSilences(machineID string, keep int) (string, []any) {
	return `DELETE FROM machine_silences WHERE machine_id = ? AND id NOT IN
		(SELECT id FROM machine_silences WHERE machine_id = ? ORDER BY id DESC LIMIT ?)`, []any{machineID, machineID, keep}
}

func (d *machineDialect) CloseSilence(machineID string, endedAt time.Time) (string, []any) {
	return `UPDATE machine_silences SET ended_at = ? WHERE machine_id = ? AND ended_at IS NULL`, []any{utcStamp(endedAt), machineID}
}

func (d *machineDialect) SelectSilences(machineID string, limit int) (string, []any) {
	return `SELECT started_at, ended_at FROM machine_silences WHERE machine_id = ? ORDER BY id DESC LIMIT ?`, []any{machineID, limit}
}

func (d *machineDialect) ScanSilence(rows *sql.Rows) (*database.MachineSilence, error) {
	var startedAt string
	var endedAt sql.NullString
	if err := rows.Scan(&startedAt, &endedAt); err != nil {
		return nil, err
	}
	return &database.MachineSilence{StartedAt: parseStamp(startedAt), EndedAt: parseNullableStamp(endedAt)}, nil
}

var _ database.MachineDialect = (*machineDialect)(nil)
