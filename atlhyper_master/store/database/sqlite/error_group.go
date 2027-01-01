package sqlite

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type errorGroupDialect struct{ portable.ErrorGroupDialect }

func (d *Dialect) ErrorGroup() database.ErrorGroupDialect { return &errorGroupDialect{} }

// inheritRowsCond 新建时从哪几行继承（ErrorGroup.InheritFrom：旧指纹那一行、拆之前那一种与它的旧指纹那一行）
const inheritRowsCond = `FROM error_groups o WHERE o.cluster_id = ? AND o.fingerprint IN (?, ?, ?)`

// maxInheritFrom 新建时最多从几行继承（inheritRowsCond 的占位数）
const maxInheritFrom = 3

// UpsertGroup 时间都是 RFC 3339 的 UTC 秒精度，按字符串比大小即按时间；分法版本取较新的；状态码与方法这一段没有时保留上一次的。
// 新建时按 InheritFrom 继承第一次出现（取最早）与已知标记（几行都标过时取最早标的；已有的行不再继承：标记以这一行自己的为准）；
// 拆之前是哪一种记下后不再清掉（后来某一段这一种全来自 span 事件时不算分出来的）
func (d *errorGroupDialect) UpsertGroup(g *database.ErrorGroup) (string, []any) {
	first := portable.UTCStamp(g.FirstSeen)
	inherit := make([]any, maxInheritFrom)
	for i := range inherit {
		inherit[i] = ""
	}
	n := 0
	for _, fp := range g.InheritFrom {
		if fp != "" && n < maxInheritFrom {
			inherit[n] = fp
			n++
		}
	}
	rows := func() []any { return append([]any{g.ClusterID}, inherit...) }
	args := []any{g.ClusterID, g.Fingerprint, g.Service, g.Namespace, g.ErrorType, g.Operation, g.Peer, g.Class, first}
	args = append(args, rows()...)
	args = append(args, first, portable.UTCStamp(g.LastSeen))
	args = append(args, rows()...)
	args = append(args, rows()...)
	args = append(args, g.Scheme, g.StatusCode, g.Method, g.Environment, g.LegacyFingerprint, g.SplitFrom)
	return `INSERT INTO error_groups (` + portable.ErrorGroupCols + `)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?,
			MIN(?, COALESCE((SELECT MIN(o.first_seen) ` + inheritRowsCond + `), ?)),
			?,
			COALESCE((SELECT o.known_by ` + inheritRowsCond + ` AND o.known_by <> '' ORDER BY o.known_at LIMIT 1), ''),
			COALESCE((SELECT o.known_at ` + inheritRowsCond + ` AND o.known_by <> '' ORDER BY o.known_at LIMIT 1), ''),
			?, ?, ?, ?, ?, ?
		WHERE true
		ON CONFLICT(cluster_id, fingerprint) DO UPDATE SET
			namespace = excluded.namespace,
			first_seen = MIN(error_groups.first_seen, excluded.first_seen),
			last_seen = MAX(error_groups.last_seen, excluded.last_seen),
			scheme = MAX(error_groups.scheme, excluded.scheme),
			status_code = CASE WHEN excluded.status_code > 0 THEN excluded.status_code ELSE error_groups.status_code END,
			method = CASE WHEN excluded.method <> '' THEN excluded.method ELSE error_groups.method END,
			environment = excluded.environment,
			legacy_fingerprint = excluded.legacy_fingerprint,
			split_from = CASE WHEN excluded.split_from <> '' THEN excluded.split_from ELSE error_groups.split_from END`, args
}

func (d *errorGroupDialect) UpsertRefreshedUntil(clusterID string, at time.Time) (string, []any) {
	return `INSERT INTO error_group_progress (cluster_id, refreshed_until) VALUES (?, ?)
		ON CONFLICT(cluster_id) DO UPDATE SET refreshed_until = excluded.refreshed_until`, []any{clusterID, portable.UTCStamp(at)}
}

func (d *errorGroupDialect) SelectEpisodeSummaries(clusterID string) (string, []any) {
	return `SELECT e.fingerprint, COUNT(*), MAX(e.started_at),
			(SELECT x.incident_id FROM error_group_episodes x WHERE x.cluster_id = e.cluster_id AND x.fingerprint = e.fingerprint ORDER BY x.started_at DESC LIMIT 1),
			(SELECT x.ended_at = '' FROM error_group_episodes x WHERE x.cluster_id = e.cluster_id AND x.fingerprint = e.fingerprint ORDER BY x.started_at DESC LIMIT 1)
		FROM error_group_episodes e WHERE e.cluster_id = ? GROUP BY e.fingerprint`, []any{clusterID}
}

var _ database.ErrorGroupDialect = (*errorGroupDialect)(nil)
