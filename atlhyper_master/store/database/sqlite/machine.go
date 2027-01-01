package sqlite

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

// Machine 见 database.Dialect
func (d *Dialect) Machine() database.MachineDialect { return &machineDialect{} }

type machineDialect struct{}

func (d *machineDialect) Insert(m *database.Machine, limit int) (string, []any) {
	return `INSERT INTO machines (id, cluster_id, name, token_hash, token_issued_at, sometimes_off, collect, created_by, created_at)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?
		WHERE (SELECT COUNT(*) FROM machines WHERE cluster_id = ? AND revoked_at IS NULL) < ?
		ON CONFLICT DO NOTHING`,
		[]any{m.ID, m.ClusterID, m.Name, m.TokenHash, portable.UTCStamp(m.TokenIssuedAt), portable.BoolToInt(m.SometimesOff), m.Collect, m.CreatedBy, portable.UTCStamp(m.CreatedAt), m.ClusterID, limit}
}

func (d *machineDialect) CountByName(clusterID, name string) (string, []any) {
	return `SELECT COUNT(*) FROM machines WHERE cluster_id = ? AND name = ? AND revoked_at IS NULL`, []any{clusterID, name}
}

func (d *machineDialect) SelectLive() (string, []any) {
	return `SELECT m.id, m.cluster_id, m.name, m.token_hash, m.token_issued_at, m.sometimes_off, m.collect, m.installed, m.created_by, m.created_at, m.last_seen_at,
			s.started_at, COALESCE(s.lead_id, '')
		FROM machines m LEFT JOIN machine_silences s ON s.machine_id = m.id AND s.ended_at IS NULL
		WHERE m.revoked_at IS NULL ORDER BY m.cluster_id, m.name`, nil
}

func (d *machineDialect) ScanRow(rows *sql.Rows) (*database.Machine, error) {
	m := &database.Machine{}
	var issuedAt, createdAt string
	var seenAt, silentSince sql.NullString
	if err := rows.Scan(&m.ID, &m.ClusterID, &m.Name, &m.TokenHash, &issuedAt, &m.SometimesOff, &m.Collect, &m.Installed, &m.CreatedBy, &createdAt, &seenAt, &silentSince, &m.SilentWith); err != nil {
		return nil, err
	}
	m.TokenIssuedAt, m.CreatedAt = portable.ParseStamp(issuedAt), portable.ParseStamp(createdAt)
	m.LastSeenAt, m.SilentSince = portable.ParseNullableStamp(seenAt), portable.ParseNullableStamp(silentSince)
	return m, nil
}

func (d *machineDialect) UpdateSometimesOff(id string, sometimesOff bool) (string, []any) {
	return `UPDATE machines SET sometimes_off = ? WHERE id = ? AND revoked_at IS NULL`, []any{portable.BoolToInt(sometimesOff), id}
}

func (d *machineDialect) UpdateCollect(id, collect string) (string, []any) {
	return `UPDATE machines SET collect = ? WHERE id = ? AND revoked_at IS NULL`, []any{collect, id}
}

func (d *machineDialect) UpdateInstalled(id, installed string) (string, []any) {
	return `UPDATE machines SET installed = ? WHERE id = ? AND revoked_at IS NULL`, []any{installed, id}
}

func (d *machineDialect) UpdateToken(id, tokenHash string, issuedAt time.Time) (string, []any) {
	return `UPDATE machines SET token_hash = ?, token_issued_at = ? WHERE id = ? AND revoked_at IS NULL`, []any{tokenHash, portable.UTCStamp(issuedAt), id}
}

func (d *machineDialect) Revoke(id string, at time.Time) (string, []any) {
	return `UPDATE machines SET token_hash = '', revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, []any{portable.UTCStamp(at), id}
}

func (d *machineDialect) UpdateSeen(id string, at time.Time) (string, []any) {
	return `UPDATE machines SET last_seen_at = ? WHERE id = ? AND revoked_at IS NULL`, []any{portable.UTCStamp(at), id}
}

func (d *machineDialect) InsertSilence(machineID, leadID string, startedAt time.Time) (string, []any) {
	return `INSERT INTO machine_silences (machine_id, lead_id, started_at) VALUES (?, ?, ?)
		ON CONFLICT (machine_id) WHERE ended_at IS NULL DO NOTHING`, []any{machineID, leadID, portable.UTCStamp(startedAt)}
}

func (d *machineDialect) TrimSilences(machineID string, keep int) (string, []any) {
	return `DELETE FROM machine_silences WHERE machine_id = ? AND id NOT IN
		(SELECT id FROM machine_silences WHERE machine_id = ? ORDER BY id DESC LIMIT ?)`, []any{machineID, machineID, keep}
}

func (d *machineDialect) CloseSilence(machineID string, endedAt time.Time) (string, []any) {
	return `UPDATE machine_silences SET ended_at = ? WHERE machine_id = ? AND ended_at IS NULL`, []any{portable.UTCStamp(endedAt), machineID}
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
	return &database.MachineSilence{StartedAt: portable.ParseStamp(startedAt), EndedAt: portable.ParseNullableStamp(endedAt)}, nil
}

var _ database.MachineDialect = (*machineDialect)(nil)
