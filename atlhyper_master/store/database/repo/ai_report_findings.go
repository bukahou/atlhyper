package repo

import (
	"context"
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

// LatestFindings 见 database.AIReportRepository
func (r *aiReportRepo) LatestFindings(ctx context.Context, clusterID string) (map[string]*database.AIReport, error) {
	return r.latestOf(ctx, clusterID, "analysis")
}

// LatestQuickLooks 见 database.AIReportRepository
func (r *aiReportRepo) LatestQuickLooks(ctx context.Context, clusterID string) (map[string]*database.AIReport, error) {
	return r.latestOf(ctx, clusterID, "background")
}

// latestOf 各起事件这个角色最近的一份
func (r *aiReportRepo) latestOf(ctx context.Context, clusterID, role string) (map[string]*database.AIReport, error) {
	scan := func(rows *sql.Rows) (string, *database.AIReport, error) {
		report, err := r.dialect.ScanLatest(rows)
		if err != nil {
			return "", nil, err
		}
		report.ClusterID, report.Role = clusterID, role
		return report.IncidentID, report, nil
	}
	query, args := r.dialect.SelectLatest(clusterID, role)
	return queryMap(ctx, r.db, scan, query, args...)
}
