package portable

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type ErrorGroupDialect struct{}

const ErrorGroupCols = `cluster_id, fingerprint, service, namespace, error_type, operation, peer, class, first_seen, last_seen, known_by, known_at, scheme, status_code, method, environment, legacy_fingerprint, split_from`

func (d *ErrorGroupDialect) SelectSuccessors(clusterID, legacyFingerprint string, limit int) (string, []any) {
	return `SELECT ` + ErrorGroupCols + ` FROM error_groups WHERE cluster_id = ? AND legacy_fingerprint = ? AND legacy_fingerprint <> '' ORDER BY last_seen DESC LIMIT ?`,
		[]any{clusterID, legacyFingerprint, limit}
}

func (d *ErrorGroupDialect) SelectSplitFrom(clusterID, splitFrom string, limit int) (string, []any) {
	return `SELECT ` + ErrorGroupCols + ` FROM error_groups WHERE cluster_id = ? AND split_from = ? AND split_from <> '' ORDER BY last_seen DESC LIMIT ?`,
		[]any{clusterID, splitFrom, limit}
}

func (d *ErrorGroupDialect) SelectGroups(clusterID string, limit int) (string, []any) {
	return `SELECT ` + ErrorGroupCols + ` FROM error_groups WHERE cluster_id = ? ORDER BY last_seen DESC LIMIT ?`, []any{clusterID, limit}
}

func (d *ErrorGroupDialect) SelectGroup(clusterID, fingerprint string) (string, []any) {
	return `SELECT ` + ErrorGroupCols + ` FROM error_groups WHERE cluster_id = ? AND fingerprint = ?`, []any{clusterID, fingerprint}
}

func (d *ErrorGroupDialect) SetKnown(clusterID, fingerprint, by string, at time.Time) (string, []any) {
	return `UPDATE error_groups SET known_by = ?, known_at = ? WHERE cluster_id = ? AND fingerprint = ?`,
		[]any{by, UTCStamp(at), clusterID, fingerprint}
}

func (d *ErrorGroupDialect) SelectRefreshedUntil(clusterID string) (string, []any) {
	return `SELECT refreshed_until FROM error_group_progress WHERE cluster_id = ?`, []any{clusterID}
}

func (d *ErrorGroupDialect) ScanGroup(row interface{ Scan(...any) error }) (*database.ErrorGroup, error) {
	g := &database.ErrorGroup{}
	var first, last, knownAt string
	if err := row.Scan(&g.ClusterID, &g.Fingerprint, &g.Service, &g.Namespace, &g.ErrorType, &g.Operation, &g.Peer, &g.Class, &first, &last, &g.KnownBy, &knownAt, &g.Scheme, &g.StatusCode, &g.Method, &g.Environment, &g.LegacyFingerprint, &g.SplitFrom); err != nil {
		return nil, err
	}
	g.FirstSeen, g.LastSeen = ParseStamp(first), ParseStamp(last)
	if knownAt != "" {
		g.KnownAt = ParseStamp(knownAt)
	}
	return g, nil
}

const errorEpisodeCols = `cluster_id, fingerprint, started_at, ended_at, count, incident_id`

func (d *ErrorGroupDialect) SelectOpenEpisode(clusterID, fingerprint string) (string, []any) {
	return `SELECT ` + errorEpisodeCols + ` FROM error_group_episodes WHERE cluster_id = ? AND fingerprint = ? AND ended_at = '' ORDER BY started_at DESC LIMIT 1`,
		[]any{clusterID, fingerprint}
}

func (d *ErrorGroupDialect) InsertEpisode(e *database.ErrorGroupEpisode) (string, []any) {
	ended := ""
	if !e.EndedAt.IsZero() {
		ended = UTCStamp(e.EndedAt)
	}
	return `INSERT INTO error_group_episodes (` + errorEpisodeCols + `) VALUES (?, ?, ?, ?, ?, ?)`,
		[]any{e.ClusterID, e.Fingerprint, UTCStamp(e.StartedAt), ended, e.Count, e.IncidentID}
}

func (d *ErrorGroupDialect) AddToEpisode(clusterID, fingerprint string, startedAt time.Time, n int64) (string, []any) {
	return `UPDATE error_group_episodes SET count = count + ? WHERE cluster_id = ? AND fingerprint = ? AND started_at = ?`,
		[]any{n, clusterID, fingerprint, UTCStamp(startedAt)}
}

// FillEpisodeIncident 只补空的：已有事件号的一回不改
func (d *ErrorGroupDialect) FillEpisodeIncident(clusterID, fingerprint string, startedAt time.Time, incidentID string) (string, []any) {
	return `UPDATE error_group_episodes SET incident_id = ? WHERE cluster_id = ? AND fingerprint = ? AND started_at = ? AND incident_id = ''`,
		[]any{incidentID, clusterID, fingerprint, UTCStamp(startedAt)}
}

func (d *ErrorGroupDialect) CloseQuietEpisodes(clusterID string, quietSince time.Time) (string, []any) {
	return `UPDATE error_group_episodes SET ended_at = (
			SELECT g.last_seen FROM error_groups g WHERE g.cluster_id = error_group_episodes.cluster_id AND g.fingerprint = error_group_episodes.fingerprint)
		WHERE cluster_id = ? AND ended_at = '' AND EXISTS (
			SELECT 1 FROM error_groups g WHERE g.cluster_id = error_group_episodes.cluster_id AND g.fingerprint = error_group_episodes.fingerprint AND g.last_seen < ?)`,
		[]any{clusterID, UTCStamp(quietSince)}
}

func (d *ErrorGroupDialect) SelectEpisodes(clusterID, fingerprint string, limit int) (string, []any) {
	return `SELECT ` + errorEpisodeCols + ` FROM error_group_episodes WHERE cluster_id = ? AND fingerprint = ? ORDER BY started_at DESC LIMIT ?`,
		[]any{clusterID, fingerprint, limit}
}

func (d *ErrorGroupDialect) ScanEpisode(row interface{ Scan(...any) error }) (*database.ErrorGroupEpisode, error) {
	e := &database.ErrorGroupEpisode{}
	var started, ended string
	if err := row.Scan(&e.ClusterID, &e.Fingerprint, &started, &ended, &e.Count, &e.IncidentID); err != nil {
		return nil, err
	}
	e.StartedAt = ParseStamp(started)
	if ended != "" {
		e.EndedAt = ParseStamp(ended)
	}
	return e, nil
}

func (d *ErrorGroupDialect) SelectIncidentFingerprints(clusterID, incidentID string) (string, []any) {
	return `SELECT DISTINCT fingerprint FROM error_group_episodes WHERE cluster_id = ? AND incident_id = ? AND incident_id <> '' ORDER BY fingerprint`,
		[]any{clusterID, incidentID}
}

func (d *ErrorGroupDialect) ScanEpisodeSummary(row interface{ Scan(...any) error }) (*database.ErrorEpisodeSummary, error) {
	s := &database.ErrorEpisodeSummary{}
	var latest string
	var open int
	if err := row.Scan(&s.Fingerprint, &s.Episodes, &latest, &s.LatestIncidentID, &open); err != nil {
		return nil, err
	}
	s.LatestStartedAt, s.LatestOpen = ParseStamp(latest), open != 0
	return s, nil
}

func (d *ErrorGroupDialect) DeleteBefore() []string {
	return []string{
		`DELETE FROM error_group_episodes WHERE ended_at != '' AND ended_at < ?`,
		`DELETE FROM error_group_episodes WHERE EXISTS (SELECT 1 FROM error_groups g
			WHERE g.cluster_id = error_group_episodes.cluster_id AND g.fingerprint = error_group_episodes.fingerprint AND g.last_seen < ?)`,
		`DELETE FROM error_groups WHERE last_seen < ?`,
	}
}
