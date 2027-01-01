package repo

import (
	"context"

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
	rows, err := r.db.QueryContext(ctx, `SELECT r.id, r.incident_id, COALESCE(r.summary, ''), COALESCE(r.root_cause_analysis, ''), r.findings FROM ai_reports r
		JOIN (SELECT MAX(id) AS id FROM ai_reports WHERE cluster_id = ? AND role = ? AND incident_id != '' GROUP BY incident_id) latest ON latest.id = r.id`, clusterID, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*database.AIReport{}
	for rows.Next() {
		report := &database.AIReport{ClusterID: clusterID, Role: role}
		if err := rows.Scan(&report.ID, &report.IncidentID, &report.Summary, &report.RootCauseAnalysis, &report.Findings); err != nil {
			return nil, err
		}
		out[report.IncidentID] = report
	}
	return out, rows.Err()
}
