// AIReport Dialect 里写法通用的语句
package portable

import (
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type AIReportDialect struct{}

func (d *AIReportDialect) DeleteBefore(before time.Time) (string, []any) {
	return `DELETE FROM ai_reports WHERE created_at < ?`, []any{UTCStamp(before)}
}

func (d *AIReportDialect) ClearOutdated(id int64, from string) (string, []any) {
	return `UPDATE ai_reports SET outdated = '' WHERE id = ? AND outdated = ?`, []any{id, from}
}

func (d *AIReportDialect) ScanRow(rows *sql.Rows) (*database.AIReport, error) {
	r := &database.AIReport{}
	var incidentID sql.NullString
	var evidenceAt, createdAt string
	var summary, rootCause, recommendations, similar sql.NullString
	var steps, evidence sql.NullString
	var providerName, model sql.NullString

	err := rows.Scan(&r.ID, &incidentID, &r.ClusterID, &r.Role, &r.Trigger,
		&summary, &rootCause, &recommendations, &similar,
		&steps, &evidence, &r.Findings, &r.Proposals, &r.RequestedBy, &r.Note,
		&r.IncidentSeverity, &r.IncidentMembers,
		&providerName, &model, &r.InputTokens, &r.OutputTokens, &r.DurationMs,
		&evidenceAt, &r.Outdated, &createdAt)
	if err != nil {
		return nil, err
	}

	if incidentID.Valid {
		r.IncidentID = incidentID.String
	}
	if summary.Valid {
		r.Summary = summary.String
	}
	if rootCause.Valid {
		r.RootCauseAnalysis = rootCause.String
	}
	if recommendations.Valid {
		r.Recommendations = recommendations.String
	}
	if similar.Valid {
		r.SimilarIncidents = similar.String
	}
	if steps.Valid {
		r.InvestigationSteps = steps.String
	}
	if evidence.Valid {
		r.EvidenceChain = evidence.String
	}
	if providerName.Valid {
		r.ProviderName = providerName.String
	}
	if model.Valid {
		r.Model = model.String
	}
	r.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
	if r.EvidenceAt, err = ParseOptionalStamp(evidenceAt); err != nil {
		return nil, fmt.Errorf("ai_reports.evidence_at: %w", err)
	}

	return r, nil
}

func (d *AIReportDialect) SelectLatest(clusterID, role string) (string, []any) {
	return `SELECT r.id, r.incident_id, COALESCE(r.summary, ''), COALESCE(r.root_cause_analysis, ''), r.findings FROM ai_reports r
		JOIN (SELECT MAX(id) AS id FROM ai_reports WHERE cluster_id = ? AND role = ? AND incident_id != '' GROUP BY incident_id) latest ON latest.id = r.id`, []any{clusterID, role}
}

func (d *AIReportDialect) ScanLatest(rows *sql.Rows) (*database.AIReport, error) {
	r := &database.AIReport{}
	if err := rows.Scan(&r.ID, &r.IncidentID, &r.Summary, &r.RootCauseAnalysis, &r.Findings); err != nil {
		return nil, err
	}
	return r, nil
}

// NullString 将空字符串转为 sql.NullString
func NullString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}
