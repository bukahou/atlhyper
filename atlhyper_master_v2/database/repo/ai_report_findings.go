package repo

import (
	"context"

	"AtlHyper/atlhyper_master_v2/database"
)

// LatestFindings 见 database.AIReportRepository
func (r *aiReportRepo) LatestFindings(ctx context.Context, clusterID string) (map[string]*database.AIReport, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT r.id, r.incident_id, COALESCE(r.root_cause_analysis, ''), r.findings FROM ai_reports r
		JOIN (SELECT MAX(id) AS id FROM ai_reports WHERE cluster_id = ? AND role = 'analysis' AND incident_id != '' GROUP BY incident_id) latest ON latest.id = r.id`, clusterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*database.AIReport{}
	for rows.Next() {
		report := &database.AIReport{ClusterID: clusterID, Role: "analysis"}
		if err := rows.Scan(&report.ID, &report.IncidentID, &report.RootCauseAnalysis, &report.Findings); err != nil {
			return nil, err
		}
		out[report.IncidentID] = report
	}
	return out, rows.Err()
}
