package sqlite

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type errorGroupDialect struct{}

func (d *Dialect) ErrorGroup() database.ErrorGroupDialect { return &errorGroupDialect{} }

const errorGroupCols = `cluster_id, fingerprint, service, namespace, error_type, operation, peer, class, first_seen, last_seen, known_by, known_at, scheme, status_code, method, environment, legacy_fingerprint, split_from`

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
	return `INSERT INTO error_groups (` + errorGroupCols + `)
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

func (d *errorGroupDialect) SelectSuccessors(clusterID, legacyFingerprint string, limit int) (string, []any) {
	return `SELECT ` + errorGroupCols + ` FROM error_groups WHERE cluster_id = ? AND legacy_fingerprint = ? AND legacy_fingerprint <> '' ORDER BY last_seen DESC LIMIT ?`,
		[]any{clusterID, legacyFingerprint, limit}
}

func (d *errorGroupDialect) SelectSplitFrom(clusterID, splitFrom string, limit int) (string, []any) {
	return `SELECT ` + errorGroupCols + ` FROM error_groups WHERE cluster_id = ? AND split_from = ? AND split_from <> '' ORDER BY last_seen DESC LIMIT ?`,
		[]any{clusterID, splitFrom, limit}
}

func (d *errorGroupDialect) SelectGroups(clusterID string, limit int) (string, []any) {
	return `SELECT ` + errorGroupCols + ` FROM error_groups WHERE cluster_id = ? ORDER BY last_seen DESC LIMIT ?`, []any{clusterID, limit}
}

func (d *errorGroupDialect) SelectGroup(clusterID, fingerprint string) (string, []any) {
	return `SELECT ` + errorGroupCols + ` FROM error_groups WHERE cluster_id = ? AND fingerprint = ?`, []any{clusterID, fingerprint}
}

func (d *errorGroupDialect) SetKnown(clusterID, fingerprint, by string, at time.Time) (string, []any) {
	return `UPDATE error_groups SET known_by = ?, known_at = ? WHERE cluster_id = ? AND fingerprint = ?`,
		[]any{by, portable.UTCStamp(at), clusterID, fingerprint}
}

func (d *errorGroupDialect) SelectRefreshedUntil(clusterID string) (string, []any) {
	return `SELECT refreshed_until FROM error_group_progress WHERE cluster_id = ?`, []any{clusterID}
}

func (d *errorGroupDialect) UpsertRefreshedUntil(clusterID string, at time.Time) (string, []any) {
	return `INSERT INTO error_group_progress (cluster_id, refreshed_until) VALUES (?, ?)
		ON CONFLICT(cluster_id) DO UPDATE SET refreshed_until = excluded.refreshed_until`, []any{clusterID, portable.UTCStamp(at)}
}

func (d *errorGroupDialect) ScanGroup(row interface{ Scan(...any) error }) (*database.ErrorGroup, error) {
	g := &database.ErrorGroup{}
	var first, last, knownAt string
	if err := row.Scan(&g.ClusterID, &g.Fingerprint, &g.Service, &g.Namespace, &g.ErrorType, &g.Operation, &g.Peer, &g.Class, &first, &last, &g.KnownBy, &knownAt, &g.Scheme, &g.StatusCode, &g.Method, &g.Environment, &g.LegacyFingerprint, &g.SplitFrom); err != nil {
		return nil, err
	}
	g.FirstSeen, g.LastSeen = portable.ParseStamp(first), portable.ParseStamp(last)
	if knownAt != "" {
		g.KnownAt = portable.ParseStamp(knownAt)
	}
	return g, nil
}

const errorEpisodeCols = `cluster_id, fingerprint, started_at, ended_at, count, incident_id`

func (d *errorGroupDialect) SelectOpenEpisode(clusterID, fingerprint string) (string, []any) {
	return `SELECT ` + errorEpisodeCols + ` FROM error_group_episodes WHERE cluster_id = ? AND fingerprint = ? AND ended_at = '' ORDER BY started_at DESC LIMIT 1`,
		[]any{clusterID, fingerprint}
}

func (d *errorGroupDialect) InsertEpisode(e *database.ErrorGroupEpisode) (string, []any) {
	ended := ""
	if !e.EndedAt.IsZero() {
		ended = portable.UTCStamp(e.EndedAt)
	}
	return `INSERT INTO error_group_episodes (` + errorEpisodeCols + `) VALUES (?, ?, ?, ?, ?, ?)`,
		[]any{e.ClusterID, e.Fingerprint, portable.UTCStamp(e.StartedAt), ended, e.Count, e.IncidentID}
}

func (d *errorGroupDialect) AddToEpisode(clusterID, fingerprint string, startedAt time.Time, n int64) (string, []any) {
	return `UPDATE error_group_episodes SET count = count + ? WHERE cluster_id = ? AND fingerprint = ? AND started_at = ?`,
		[]any{n, clusterID, fingerprint, portable.UTCStamp(startedAt)}
}

// FillEpisodeIncident 只补空的：已有事件号的一回不改
func (d *errorGroupDialect) FillEpisodeIncident(clusterID, fingerprint string, startedAt time.Time, incidentID string) (string, []any) {
	return `UPDATE error_group_episodes SET incident_id = ? WHERE cluster_id = ? AND fingerprint = ? AND started_at = ? AND incident_id = ''`,
		[]any{incidentID, clusterID, fingerprint, portable.UTCStamp(startedAt)}
}

func (d *errorGroupDialect) CloseQuietEpisodes(clusterID string, quietSince time.Time) (string, []any) {
	return `UPDATE error_group_episodes SET ended_at = (
			SELECT g.last_seen FROM error_groups g WHERE g.cluster_id = error_group_episodes.cluster_id AND g.fingerprint = error_group_episodes.fingerprint)
		WHERE cluster_id = ? AND ended_at = '' AND EXISTS (
			SELECT 1 FROM error_groups g WHERE g.cluster_id = error_group_episodes.cluster_id AND g.fingerprint = error_group_episodes.fingerprint AND g.last_seen < ?)`,
		[]any{clusterID, portable.UTCStamp(quietSince)}
}

func (d *errorGroupDialect) SelectEpisodes(clusterID, fingerprint string, limit int) (string, []any) {
	return `SELECT ` + errorEpisodeCols + ` FROM error_group_episodes WHERE cluster_id = ? AND fingerprint = ? ORDER BY started_at DESC LIMIT ?`,
		[]any{clusterID, fingerprint, limit}
}

func (d *errorGroupDialect) ScanEpisode(row interface{ Scan(...any) error }) (*database.ErrorGroupEpisode, error) {
	e := &database.ErrorGroupEpisode{}
	var started, ended string
	if err := row.Scan(&e.ClusterID, &e.Fingerprint, &started, &ended, &e.Count, &e.IncidentID); err != nil {
		return nil, err
	}
	e.StartedAt = portable.ParseStamp(started)
	if ended != "" {
		e.EndedAt = portable.ParseStamp(ended)
	}
	return e, nil
}

func (d *errorGroupDialect) SelectEpisodeSummaries(clusterID string) (string, []any) {
	return `SELECT e.fingerprint, COUNT(*), MAX(e.started_at),
			(SELECT x.incident_id FROM error_group_episodes x WHERE x.cluster_id = e.cluster_id AND x.fingerprint = e.fingerprint ORDER BY x.started_at DESC LIMIT 1),
			(SELECT x.ended_at = '' FROM error_group_episodes x WHERE x.cluster_id = e.cluster_id AND x.fingerprint = e.fingerprint ORDER BY x.started_at DESC LIMIT 1)
		FROM error_group_episodes e WHERE e.cluster_id = ? GROUP BY e.fingerprint`, []any{clusterID}
}

func (d *errorGroupDialect) SelectIncidentFingerprints(clusterID, incidentID string) (string, []any) {
	return `SELECT DISTINCT fingerprint FROM error_group_episodes WHERE cluster_id = ? AND incident_id = ? AND incident_id <> '' ORDER BY fingerprint`,
		[]any{clusterID, incidentID}
}

func (d *errorGroupDialect) ScanEpisodeSummary(row interface{ Scan(...any) error }) (*database.ErrorEpisodeSummary, error) {
	s := &database.ErrorEpisodeSummary{}
	var latest string
	var open int
	if err := row.Scan(&s.Fingerprint, &s.Episodes, &latest, &s.LatestIncidentID, &open); err != nil {
		return nil, err
	}
	s.LatestStartedAt, s.LatestOpen = portable.ParseStamp(latest), open != 0
	return s, nil
}

func (d *errorGroupDialect) DeleteBefore() []string {
	return []string{
		`DELETE FROM error_group_episodes WHERE ended_at != '' AND ended_at < ?`,
		`DELETE FROM error_group_episodes WHERE EXISTS (SELECT 1 FROM error_groups g
			WHERE g.cluster_id = error_group_episodes.cluster_id AND g.fingerprint = error_group_episodes.fingerprint AND g.last_seen < ?)`,
		`DELETE FROM error_groups WHERE last_seen < ?`,
	}
}

var _ database.ErrorGroupDialect = (*errorGroupDialect)(nil)
