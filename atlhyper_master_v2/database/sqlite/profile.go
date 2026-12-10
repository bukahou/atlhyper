package sqlite

import (
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type profileDialect struct{}

func (d *Dialect) Profile() database.ProfileDialect { return &profileDialect{} }

const profileSummaryColumns = `id, cluster_id, namespace, service, pod, kind, seconds, requested_by, captured_at, top_json, size_bytes`

func (d *profileDialect) Insert(p *database.Profile) (string, []any) {
	return `INSERT INTO profiles (` + profileSummaryColumns + `, tree_gz) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		[]any{p.ID, p.ClusterID, p.Namespace, p.Service, p.Pod, p.Kind, p.Seconds, p.RequestedBy, utcStamp(p.CapturedAt), p.TopJSON, p.SizeBytes, p.TreeGz}
}

func (d *profileDialect) SelectByID(id string) (string, []any) {
	return "SELECT " + profileSummaryColumns + ", tree_gz FROM profiles WHERE id = ?", []any{id}
}

func (d *profileDialect) SelectByService(clusterID, namespace, service string, limit int) (string, []any) {
	return "SELECT " + profileSummaryColumns + " FROM profiles WHERE cluster_id = ? AND namespace = ? AND service = ? ORDER BY captured_at DESC LIMIT ?",
		[]any{clusterID, namespace, service, limit}
}

func (d *profileDialect) SelectByRequester(requestedBy string) (string, []any) {
	return "SELECT " + profileSummaryColumns + " FROM profiles WHERE requested_by = ? ORDER BY captured_at DESC LIMIT 1", []any{requestedBy}
}

func (d *profileDialect) DeleteBefore(before time.Time) (string, []any) {
	return "DELETE FROM profiles WHERE captured_at < ?", []any{utcStamp(before)}
}

func (d *profileDialect) ScanFull(row interface{ Scan(...any) error }) (*database.Profile, error) {
	p := &database.Profile{}
	var at string
	if err := row.Scan(&p.ID, &p.ClusterID, &p.Namespace, &p.Service, &p.Pod, &p.Kind, &p.Seconds, &p.RequestedBy, &at, &p.TopJSON, &p.SizeBytes, &p.TreeGz); err != nil {
		return nil, err
	}
	p.CapturedAt = parseStamp(at)
	return p, nil
}

func (d *profileDialect) ScanSummary(row interface{ Scan(...any) error }) (*database.Profile, error) {
	p := &database.Profile{}
	var at string
	if err := row.Scan(&p.ID, &p.ClusterID, &p.Namespace, &p.Service, &p.Pod, &p.Kind, &p.Seconds, &p.RequestedBy, &at, &p.TopJSON, &p.SizeBytes); err != nil {
		return nil, err
	}
	p.CapturedAt = parseStamp(at)
	return p, nil
}

var _ database.ProfileDialect = (*profileDialect)(nil)
