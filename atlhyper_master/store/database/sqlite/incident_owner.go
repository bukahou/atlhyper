package sqlite

import (
	"strings"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type incidentOwnerDialect struct{ portable.IncidentOwnerDialect }

// SelectOwnerships 以给的编号为主，左连版本与处理人两张表：没有版本行的（加版本之前认领的）、没人认领的也各有一行
func (d *incidentOwnerDialect) SelectOwnerships(ids []string) (string, []any) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return `SELECT ids.column1, COALESCE(v.version, 0), o.user_id, o.name, o.claimed_at, o.awaiting
		FROM (VALUES ` + strings.TrimSuffix(strings.Repeat("(?),", len(ids)), ",") + `) AS ids
		LEFT JOIN incident_owner_versions v ON v.incident_id = ids.column1
		LEFT JOIN incident_owners o ON o.incident_id = ids.column1`, args
}

func (d *incidentOwnerDialect) Upsert(o *database.IncidentOwner) (string, []any) {
	return `INSERT INTO incident_owners (incident_id, user_id, name, claimed_at, awaiting) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(incident_id) DO UPDATE SET user_id = excluded.user_id, name = excluded.name, claimed_at = excluded.claimed_at, awaiting = excluded.awaiting`,
		[]any{o.IncidentID, o.UserID, o.Name, portable.UTCStamp(o.ClaimedAt), o.Awaiting}
}

// AdvanceVersion 一条语句里核对事件仍在进行、版本仍是 expected（没有那一行按 0），成立才写入 expected + 1：
// 是写语句，作为事务的第一条先拿到写锁，之后的核对与写入不会被别的连接插进来
func (d *incidentOwnerDialect) AdvanceVersion(incidentID string, expected int64) (string, []any) {
	marks := strings.TrimSuffix(strings.Repeat("?,", len(portable.OwnerActiveStates)), ",")
	args := []any{incidentID, expected + 1, incidentID}
	for _, s := range portable.OwnerActiveStates {
		args = append(args, s)
	}
	args = append(args, incidentID, expected)
	return `INSERT INTO incident_owner_versions (incident_id, version)
		SELECT ?, ?
		WHERE EXISTS (SELECT 1 FROM aiops_incidents WHERE id = ? AND state IN (` + marks + `))
			AND COALESCE((SELECT version FROM incident_owner_versions WHERE incident_id = ?), 0) = ?
		ON CONFLICT(incident_id) DO UPDATE SET version = excluded.version`, args
}

var _ database.IncidentOwnerDialect = (*incidentOwnerDialect)(nil)
