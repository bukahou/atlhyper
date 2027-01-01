package sqlite

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type profileDialect struct{}

func (d *Dialect) Profile() database.ProfileDialect { return &profileDialect{} }

const profileSummaryColumns = `id, cluster_id, namespace, service, environment, pod, kind, seconds, requested_by, captured_at, top_json, size_bytes`

func (d *profileDialect) Insert(p *database.Profile) (string, []any) {
	return `INSERT INTO profiles (` + profileSummaryColumns + `, tree_gz) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		[]any{p.ID, p.ClusterID, p.Namespace, p.Service, nullableEnv(p.Env), p.Pod, p.Kind, p.Seconds, p.RequestedBy, portable.UTCStamp(p.CapturedAt), p.TopJSON, p.SizeBytes, p.TreeGz}
}

func (d *profileDialect) SelectByID(id string) (string, []any) {
	return "SELECT " + profileSummaryColumns + ", tree_gz FROM profiles WHERE id = ?", []any{id}
}

func (d *profileDialect) SelectByService(clusterID, namespace, service string, env *string, limit int) (string, []any) {
	if env == nil {
		return "SELECT " + profileSummaryColumns + " FROM profiles WHERE cluster_id = ? AND namespace = ? AND service = ? ORDER BY captured_at DESC LIMIT ?",
			[]any{clusterID, namespace, service, limit}
	}
	// 不知道环境的（加环境之前抓的）也列出来
	return "SELECT " + profileSummaryColumns + " FROM profiles WHERE cluster_id = ? AND namespace = ? AND service = ? AND (environment IS NULL OR environment = ?) ORDER BY captured_at DESC LIMIT ?",
		[]any{clusterID, namespace, service, *env, limit}
}

func (d *profileDialect) SelectByRequester(requestedBy string) (string, []any) {
	return "SELECT " + profileSummaryColumns + " FROM profiles WHERE requested_by = ? ORDER BY captured_at DESC LIMIT 1", []any{requestedBy}
}

func (d *profileDialect) DeleteBefore(before time.Time) (string, []any) {
	return "DELETE FROM profiles WHERE captured_at < ?", []any{portable.UTCStamp(before)}
}

func (d *profileDialect) ScanFull(row interface{ Scan(...any) error }) (*database.Profile, error) {
	p := &database.Profile{}
	var at string
	var env sql.NullString
	if err := row.Scan(&p.ID, &p.ClusterID, &p.Namespace, &p.Service, &env, &p.Pod, &p.Kind, &p.Seconds, &p.RequestedBy, &at, &p.TopJSON, &p.SizeBytes, &p.TreeGz); err != nil {
		return nil, err
	}
	p.CapturedAt = portable.ParseStamp(at)
	p.Env = envOf(env)
	return p, nil
}

func (d *profileDialect) ScanSummary(row interface{ Scan(...any) error }) (*database.Profile, error) {
	p := &database.Profile{}
	var at string
	var env sql.NullString
	if err := row.Scan(&p.ID, &p.ClusterID, &p.Namespace, &p.Service, &env, &p.Pod, &p.Kind, &p.Seconds, &p.RequestedBy, &at, &p.TopJSON, &p.SizeBytes); err != nil {
		return nil, err
	}
	p.CapturedAt = portable.ParseStamp(at)
	p.Env = envOf(env)
	return p, nil
}

var _ database.ProfileDialect = (*profileDialect)(nil)

// nullableEnv 可空的环境列：nil 写 NULL
func nullableEnv(env *string) any {
	if env == nil {
		return nil
	}
	return *env
}

// envOf 读可空的环境列：NULL 为 nil
func envOf(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	s := v.String
	return &s
}
