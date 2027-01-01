package sqlite

import (
	"database/sql"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type changeEventDialect struct{}

func (d *changeEventDialect) Insert(e database.ChangeEvent) (string, []any) {
	return `INSERT INTO change_events (id, cluster_id, at, kind, entity_key, detail, actor, source, origin, command_id, release_check)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		[]any{e.ID, e.ClusterID, portable.UTCStamp(e.At), e.Kind, e.EntityKey, e.Detail, e.Actor, e.Source, e.Origin, e.CommandID, e.ReleaseCheck}
}

func (d *changeEventDialect) List(q database.ChangeEventQuery) (string, []any) {
	where, args := d.where(q)
	args = append(args, q.Limit, q.Offset)
	return `SELECT id, cluster_id, at, kind, entity_key, detail, actor, source, origin, command_id, release_check FROM change_events` + where + ` ORDER BY at DESC, id LIMIT ? OFFSET ?`, args
}

func (d *changeEventDialect) Count(q database.ChangeEventQuery) (string, []any) {
	where, args := d.where(q)
	return `SELECT COUNT(*) FROM change_events` + where, args
}

func (d *changeEventDialect) where(q database.ChangeEventQuery) (string, []any) {
	conditions := []string{"cluster_id = ?", "at >= ?"}
	args := []any{q.ClusterID, portable.UTCStamp(q.Since)}
	if !q.Until.IsZero() {
		conditions = append(conditions, "at < ?")
		args = append(args, portable.UTCStamp(q.Until))
	}
	if q.EntityKey != "" {
		conditions = append(conditions, "entity_key = ?")
		args = append(args, q.EntityKey)
	}
	if len(q.Kinds) > 0 {
		conditions = append(conditions, "kind IN ("+placeholders(len(q.Kinds))+")")
		for _, k := range q.Kinds {
			args = append(args, k)
		}
	}
	if q.Namespace != "" {
		// 实体键 namespace/type/name：前缀比较，命名空间里的 % 与 _ 不当通配
		conditions = append(conditions, "substr(entity_key, 1, ?) = ?")
		args = append(args, len(q.Namespace)+1, q.Namespace+"/")
	}
	if len(q.Origins) > 0 {
		conditions = append(conditions, "origin IN ("+placeholders(len(q.Origins))+")")
		for _, o := range q.Origins {
			args = append(args, o)
		}
	}
	return " WHERE " + strings.Join(conditions, " AND "), args
}

func (d *changeEventDialect) SetReleaseCheck(ids []string, check string) (string, []any) {
	args := []any{check}
	for _, id := range ids {
		args = append(args, id)
	}
	return "UPDATE change_events SET release_check = ? WHERE id IN (" + placeholders(len(ids)) + ")", args
}

func (d *changeEventDialect) LatestByKind(clusterID, kind string) (string, []any) {
	return "SELECT entity_key, MAX(at) FROM change_events WHERE cluster_id = ? AND kind = ? GROUP BY entity_key", []any{clusterID, kind}
}

func (d *changeEventDialect) DeleteBefore(before time.Time) (string, []any) {
	return "DELETE FROM change_events WHERE at < ?", []any{portable.UTCStamp(before)}
}

func (d *changeEventDialect) AbsorbedCommandIDs(clusterID string, commandIDs []string) (string, []any) {
	args := []any{clusterID}
	for _, id := range commandIDs {
		args = append(args, id)
	}
	return "SELECT DISTINCT command_id FROM change_events WHERE cluster_id = ? AND command_id IN (" + placeholders(len(commandIDs)) + ")", args
}

func (d *changeEventDialect) ScanRow(rows *sql.Rows) (database.ChangeEvent, error) {
	var e database.ChangeEvent
	var at string
	err := rows.Scan(&e.ID, &e.ClusterID, &at, &e.Kind, &e.EntityKey, &e.Detail, &e.Actor, &e.Source, &e.Origin, &e.CommandID, &e.ReleaseCheck)
	e.At = portable.ParseStamp(at)
	return e, err
}

// placeholders n 个以逗号分隔的 ?
func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

var _ database.ChangeEventDialect = (*changeEventDialect)(nil)
