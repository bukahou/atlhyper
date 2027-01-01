package portable

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type MachineDialect struct{}

func (d *MachineDialect) CountByName(clusterID, name string) (string, []any) {
	return `SELECT COUNT(*) FROM machines WHERE cluster_id = ? AND name = ? AND revoked_at IS NULL`, []any{clusterID, name}
}

func (d *MachineDialect) SelectLive() (string, []any) {
	return `SELECT m.id, m.cluster_id, m.name, m.token_hash, m.token_issued_at, m.sometimes_off, m.collect, m.installed, m.created_by, m.created_at, m.last_seen_at,
			s.started_at, COALESCE(s.lead_id, '')
		FROM machines m LEFT JOIN machine_silences s ON s.machine_id = m.id AND s.ended_at IS NULL
		WHERE m.revoked_at IS NULL ORDER BY m.cluster_id, m.name`, nil
}

func (d *MachineDialect) ScanRow(rows *sql.Rows) (*database.Machine, error) {
	m := &database.Machine{}
	var issuedAt, createdAt string
	var seenAt, silentSince sql.NullString
	if err := rows.Scan(&m.ID, &m.ClusterID, &m.Name, &m.TokenHash, &issuedAt, &m.SometimesOff, &m.Collect, &m.Installed, &m.CreatedBy, &createdAt, &seenAt, &silentSince, &m.SilentWith); err != nil {
		return nil, err
	}
	m.TokenIssuedAt, m.CreatedAt = ParseStamp(issuedAt), ParseStamp(createdAt)
	m.LastSeenAt, m.SilentSince = ParseNullableStamp(seenAt), ParseNullableStamp(silentSince)
	return m, nil
}

func (d *MachineDialect) UpdateSometimesOff(id string, sometimesOff bool) (string, []any) {
	return `UPDATE machines SET sometimes_off = ? WHERE id = ? AND revoked_at IS NULL`, []any{BoolToInt(sometimesOff), id}
}

func (d *MachineDialect) UpdateCollect(id, collect string) (string, []any) {
	return `UPDATE machines SET collect = ? WHERE id = ? AND revoked_at IS NULL`, []any{collect, id}
}

func (d *MachineDialect) UpdateInstalled(id, installed string) (string, []any) {
	return `UPDATE machines SET installed = ? WHERE id = ? AND revoked_at IS NULL`, []any{installed, id}
}

func (d *MachineDialect) UpdateToken(id, tokenHash string, issuedAt time.Time) (string, []any) {
	return `UPDATE machines SET token_hash = ?, token_issued_at = ? WHERE id = ? AND revoked_at IS NULL`, []any{tokenHash, UTCStamp(issuedAt), id}
}

func (d *MachineDialect) Revoke(id string, at time.Time) (string, []any) {
	return `UPDATE machines SET token_hash = '', revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, []any{UTCStamp(at), id}
}

func (d *MachineDialect) UpdateSeen(id string, at time.Time) (string, []any) {
	return `UPDATE machines SET last_seen_at = ? WHERE id = ? AND revoked_at IS NULL`, []any{UTCStamp(at), id}
}

func (d *MachineDialect) CloseSilence(machineID string, endedAt time.Time) (string, []any) {
	return `UPDATE machine_silences SET ended_at = ? WHERE machine_id = ? AND ended_at IS NULL`, []any{UTCStamp(endedAt), machineID}
}

func (d *MachineDialect) SelectSilences(machineID string, limit int) (string, []any) {
	return `SELECT started_at, ended_at FROM machine_silences WHERE machine_id = ? ORDER BY id DESC LIMIT ?`, []any{machineID, limit}
}

func (d *MachineDialect) ScanSilence(rows *sql.Rows) (*database.MachineSilence, error) {
	var startedAt string
	var endedAt sql.NullString
	if err := rows.Scan(&startedAt, &endedAt); err != nil {
		return nil, err
	}
	return &database.MachineSilence{StartedAt: ParseStamp(startedAt), EndedAt: ParseNullableStamp(endedAt)}, nil
}
