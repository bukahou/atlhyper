package mysql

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
	return `SELECT ids.id, COALESCE(v.version, 0), o.user_id, o.name, o.claimed_at, o.awaiting
		FROM (SELECT ? AS id` + strings.Repeat(" UNION ALL SELECT ?", max(len(ids)-1, 0)) + `) AS ids
		LEFT JOIN incident_owner_versions v ON v.incident_id = ids.id
		LEFT JOIN incident_owners o ON o.incident_id = ids.id`, args
}

func (d *incidentOwnerDialect) Upsert(o *database.IncidentOwner) (string, []any) {
	return `INSERT INTO incident_owners (incident_id, user_id, name, claimed_at, awaiting) VALUES (?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE user_id = VALUES(user_id), name = VALUES(name), claimed_at = VALUES(claimed_at), awaiting = VALUES(awaiting)`,
		[]any{o.IncidentID, o.UserID, o.Name, portable.UTCStamp(o.ClaimedAt), o.Awaiting}
}

// AdvanceVersion 一条语句里核对事件仍在进行、版本仍是 expected（没有那一行按 0），成立才写入 expected + 1，写成时影响恰好一行。
// 有那一行的改它（改的时候锁着，后一个读到的是新版本、影响 0 行），没有的新写一行（同时两个都来写时后一个撞主键）
func (d *incidentOwnerDialect) AdvanceVersion(incidentID string, expected int64) (string, []any) {
	active := `EXISTS (SELECT 1 FROM aiops_incidents WHERE id = ? AND state IN (?` + strings.Repeat(",?", len(portable.OwnerActiveStates)-1) + `))`
	args := []any{incidentID, expected + 1, incidentID}
	query := `INSERT INTO incident_owner_versions (incident_id, version) SELECT ?, ? FROM DUAL WHERE ` + active +
		` AND NOT EXISTS (SELECT 1 FROM incident_owner_versions WHERE incident_id = ?)`
	last := []any{incidentID}
	if expected > 0 {
		query = `UPDATE incident_owner_versions SET version = ? WHERE incident_id = ? AND version = ? AND ` + active
		args, last = []any{expected + 1, incidentID, expected, incidentID}, nil
	}
	for _, state := range portable.OwnerActiveStates {
		args = append(args, state)
	}
	return query, append(args, last...)
}

var _ database.IncidentOwnerDialect = (*incidentOwnerDialect)(nil)
