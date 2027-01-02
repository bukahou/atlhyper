// AIReport MySQL Dialect 实现
package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type aiReportDialect struct{ portable.AIReportDialect }

// insertAIReport 写一行（列与 aiReportValues 同一个次序），后面接 VALUES 或 SELECT
const (
	insertAIReport = `INSERT INTO ai_reports
		(incident_id, cluster_id, role, ` + triggerColumn + `,
		 summary, root_cause_analysis, recommendations, similar_incidents,
		 investigation_steps, evidence_chain, findings, proposals, requested_by, note,
		 incident_severity, incident_members,
		 provider_name, model, input_tokens, output_tokens, duration_ms,
		 evidence_at, outdated, created_at)`
	aiReportPlaceholders = `?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?`
)

func aiReportValues(r *database.AIReport) []any {
	return []any{
		portable.NullString(r.IncidentID), r.ClusterID, r.Role, r.Trigger,
		r.Summary, r.RootCauseAnalysis, r.Recommendations, r.SimilarIncidents,
		r.InvestigationSteps, r.EvidenceChain, r.Findings, r.Proposals, r.RequestedBy, r.Note,
		r.IncidentSeverity, r.IncidentMembers,
		r.ProviderName, r.Model, r.InputTokens, r.OutputTokens, r.DurationMs,
		portable.OptionalStamp(r.EvidenceAt), r.Outdated, portable.UTCStamp(r.CreatedAt),
	}
}

func (d *aiReportDialect) Insert(r *database.AIReport) (string, []any) {
	return insertAIReport + ` VALUES (` + aiReportPlaceholders + `)`, aiReportValues(r)
}

func (d *aiReportDialect) InsertIfIncident(r *database.AIReport, mark database.IncidentMark) (string, []any) {
	return insertAIReport + ` SELECT ` + aiReportPlaceholders + ` FROM DUAL WHERE EXISTS (SELECT 1 FROM aiops_incidents WHERE id = ? AND state = ? AND recurrence = ?)`,
		append(aiReportValues(r), mark.ID, mark.State, mark.Recurrence)
}

// newestReportFirst 新的在前：同一秒的按编号（与 database.AIReport.NewerThan 同一个次序）
const newestReportFirst = ` ORDER BY created_at DESC, id DESC`

func (d *aiReportDialect) SelectByIncident(incidentID string) (string, []any) {
	return selectAIReportColumns + ` FROM ai_reports WHERE incident_id = ?` + newestReportFirst, []any{incidentID}
}

func (d *aiReportDialect) SelectByID(id int64) (string, []any) {
	return selectAIReportColumns + ` FROM ai_reports WHERE id = ?`, []any{id}
}

func (d *aiReportDialect) ReplaceTrigger(id int64, from, to string) (string, []any) {
	return `UPDATE ai_reports SET ` + triggerColumn + ` = ? WHERE id = ? AND ` + triggerColumn + ` = ?`, []any{to, id, from}
}

// selectAIReportColumns 共用的 SELECT 列列表
const selectAIReportColumns = `SELECT id, incident_id, cluster_id, role, ` + triggerColumn + `,
	summary, root_cause_analysis, recommendations, similar_incidents,
	investigation_steps, evidence_chain, findings, proposals, requested_by, note,
	incident_severity, incident_members,
	provider_name, model, input_tokens, output_tokens, duration_ms,
	evidence_at, outdated, created_at`

var _ database.AIReportDialect = (*aiReportDialect)(nil)
