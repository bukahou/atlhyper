package sqlite

import (
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type errorGroupDialect struct{}

func (d *Dialect) ErrorGroup() database.ErrorGroupDialect { return &errorGroupDialect{} }

const errorGroupCols = `cluster_id, fingerprint, service, namespace, error_type, operation, peer, class, first_seen, last_seen, known_by, known_at, scheme, status_code, method, environment, legacy_fingerprint`

// legacyRowCond 分法改之前记下的、指纹等于旧指纹的那一行（新建时从它继承）
const legacyRowCond = `FROM error_groups o WHERE o.cluster_id = ? AND o.fingerprint = ? AND o.legacy_fingerprint = ''`

// UpsertGroup 时间都是 RFC 3339 的 UTC 秒精度，按字符串比大小即按时间；分法版本取较新的；状态码与方法这一段没有时保留上一次的。
// 新建时按旧指纹继承第一次出现（取早）与已知标记（已有的行不再继承：标记以这一行自己的为准）
func (d *errorGroupDialect) UpsertGroup(g *database.ErrorGroup) (string, []any) {
	first := utcStamp(g.FirstSeen)
	return `INSERT INTO error_groups (` + errorGroupCols + `)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?,
			MIN(?, COALESCE((SELECT o.first_seen ` + legacyRowCond + `), ?)),
			?,
			COALESCE((SELECT o.known_by ` + legacyRowCond + `), ''),
			COALESCE((SELECT o.known_at ` + legacyRowCond + `), ''),
			?, ?, ?, ?, ?
		WHERE true
		ON CONFLICT(cluster_id, fingerprint) DO UPDATE SET
			namespace = excluded.namespace,
			first_seen = MIN(error_groups.first_seen, excluded.first_seen),
			last_seen = MAX(error_groups.last_seen, excluded.last_seen),
			scheme = MAX(error_groups.scheme, excluded.scheme),
			status_code = CASE WHEN excluded.status_code > 0 THEN excluded.status_code ELSE error_groups.status_code END,
			method = CASE WHEN excluded.method <> '' THEN excluded.method ELSE error_groups.method END,
			environment = excluded.environment,
			legacy_fingerprint = excluded.legacy_fingerprint`,
		[]any{g.ClusterID, g.Fingerprint, g.Service, g.Namespace, g.ErrorType, g.Operation, g.Peer, g.Class,
			first, g.ClusterID, g.LegacyFingerprint, first,
			utcStamp(g.LastSeen),
			g.ClusterID, g.LegacyFingerprint,
			g.ClusterID, g.LegacyFingerprint,
			g.Scheme, g.StatusCode, g.Method, g.Environment, g.LegacyFingerprint}
}

func (d *errorGroupDialect) SelectSuccessors(clusterID, legacyFingerprint string, limit int) (string, []any) {
	return `SELECT ` + errorGroupCols + ` FROM error_groups WHERE cluster_id = ? AND legacy_fingerprint = ? AND legacy_fingerprint <> '' ORDER BY last_seen DESC LIMIT ?`,
		[]any{clusterID, legacyFingerprint, limit}
}

func (d *errorGroupDialect) SelectGroups(clusterID string, limit int) (string, []any) {
	return `SELECT ` + errorGroupCols + ` FROM error_groups WHERE cluster_id = ? ORDER BY last_seen DESC LIMIT ?`, []any{clusterID, limit}
}

func (d *errorGroupDialect) SelectGroup(clusterID, fingerprint string) (string, []any) {
	return `SELECT ` + errorGroupCols + ` FROM error_groups WHERE cluster_id = ? AND fingerprint = ?`, []any{clusterID, fingerprint}
}

func (d *errorGroupDialect) SetKnown(clusterID, fingerprint, by string, at time.Time) (string, []any) {
	return `UPDATE error_groups SET known_by = ?, known_at = ? WHERE cluster_id = ? AND fingerprint = ?`,
		[]any{by, utcStamp(at), clusterID, fingerprint}
}

func (d *errorGroupDialect) SelectRefreshedUntil(clusterID string) (string, []any) {
	return `SELECT refreshed_until FROM error_group_progress WHERE cluster_id = ?`, []any{clusterID}
}

func (d *errorGroupDialect) UpsertRefreshedUntil(clusterID string, at time.Time) (string, []any) {
	return `INSERT INTO error_group_progress (cluster_id, refreshed_until) VALUES (?, ?)
		ON CONFLICT(cluster_id) DO UPDATE SET refreshed_until = excluded.refreshed_until`, []any{clusterID, utcStamp(at)}
}

func (d *errorGroupDialect) ScanGroup(row interface{ Scan(...any) error }) (*database.ErrorGroup, error) {
	g := &database.ErrorGroup{}
	var first, last, knownAt string
	if err := row.Scan(&g.ClusterID, &g.Fingerprint, &g.Service, &g.Namespace, &g.ErrorType, &g.Operation, &g.Peer, &g.Class, &first, &last, &g.KnownBy, &knownAt, &g.Scheme, &g.StatusCode, &g.Method, &g.Environment, &g.LegacyFingerprint); err != nil {
		return nil, err
	}
	g.FirstSeen, g.LastSeen = parseStamp(first), parseStamp(last)
	if knownAt != "" {
		g.KnownAt = parseStamp(knownAt)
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
		ended = utcStamp(e.EndedAt)
	}
	return `INSERT INTO error_group_episodes (` + errorEpisodeCols + `) VALUES (?, ?, ?, ?, ?, ?)`,
		[]any{e.ClusterID, e.Fingerprint, utcStamp(e.StartedAt), ended, e.Count, e.IncidentID}
}

func (d *errorGroupDialect) AddToEpisode(clusterID, fingerprint string, startedAt time.Time, n int64) (string, []any) {
	return `UPDATE error_group_episodes SET count = count + ? WHERE cluster_id = ? AND fingerprint = ? AND started_at = ?`,
		[]any{n, clusterID, fingerprint, utcStamp(startedAt)}
}

// FillEpisodeIncident 只补空的：已有事件号的一回不改
func (d *errorGroupDialect) FillEpisodeIncident(clusterID, fingerprint string, startedAt time.Time, incidentID string) (string, []any) {
	return `UPDATE error_group_episodes SET incident_id = ? WHERE cluster_id = ? AND fingerprint = ? AND started_at = ? AND incident_id = ''`,
		[]any{incidentID, clusterID, fingerprint, utcStamp(startedAt)}
}

func (d *errorGroupDialect) CloseQuietEpisodes(clusterID string, quietSince time.Time) (string, []any) {
	return `UPDATE error_group_episodes SET ended_at = (
			SELECT g.last_seen FROM error_groups g WHERE g.cluster_id = error_group_episodes.cluster_id AND g.fingerprint = error_group_episodes.fingerprint)
		WHERE cluster_id = ? AND ended_at = '' AND EXISTS (
			SELECT 1 FROM error_groups g WHERE g.cluster_id = error_group_episodes.cluster_id AND g.fingerprint = error_group_episodes.fingerprint AND g.last_seen < ?)`,
		[]any{clusterID, utcStamp(quietSince)}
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
	e.StartedAt = parseStamp(started)
	if ended != "" {
		e.EndedAt = parseStamp(ended)
	}
	return e, nil
}

func (d *errorGroupDialect) SelectEpisodeSummaries(clusterID string) (string, []any) {
	return `SELECT e.fingerprint, COUNT(*), MAX(e.started_at),
			(SELECT x.incident_id FROM error_group_episodes x WHERE x.cluster_id = e.cluster_id AND x.fingerprint = e.fingerprint ORDER BY x.started_at DESC LIMIT 1),
			(SELECT x.ended_at = '' FROM error_group_episodes x WHERE x.cluster_id = e.cluster_id AND x.fingerprint = e.fingerprint ORDER BY x.started_at DESC LIMIT 1)
		FROM error_group_episodes e WHERE e.cluster_id = ? GROUP BY e.fingerprint`, []any{clusterID}
}

func (d *errorGroupDialect) ScanEpisodeSummary(row interface{ Scan(...any) error }) (*database.ErrorEpisodeSummary, error) {
	s := &database.ErrorEpisodeSummary{}
	var latest string
	var open int
	if err := row.Scan(&s.Fingerprint, &s.Episodes, &latest, &s.LatestIncidentID, &open); err != nil {
		return nil, err
	}
	s.LatestStartedAt, s.LatestOpen = parseStamp(latest), open != 0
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
