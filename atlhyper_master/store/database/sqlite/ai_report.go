// AIReport SQLite Dialect 实现
package sqlite

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type aiReportDialect struct{ portable.AIReportDialect }

// insertAIReport 写一行（列与 aiReportValues 同一个次序），后面接 VALUES 或 SELECT
const (
	insertAIReport = `INSERT INTO ai_reports
		(incident_id, cluster_id, role, trigger,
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
	return insertAIReport + ` SELECT ` + aiReportPlaceholders + ` WHERE EXISTS (SELECT 1 FROM aiops_incidents WHERE id = ? AND state = ? AND recurrence = ?)`,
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

// stepRounds 一份报告的调查步骤逐轮展开（不是合法 JSON 数组时为空）；stepCalls 一轮里的调用（不是对象数组时为空）
const (
	stepRounds = `json_each(CASE WHEN json_valid(investigation_steps) AND json_type(investigation_steps) = 'array' THEN investigation_steps ELSE '[]' END)`
	stepCalls  = `json_each(CASE WHEN rd.type = 'object' AND json_type(rd.value, '$.toolCalls') = 'array' THEN json_extract(rd.value, '$.toolCalls') ELSE '[]' END)`
	// expiredStepCall 内容档、摘要还在、没标占位的一次调用
	expiredStepCall = `c.type = 'object' AND json_extract(CASE WHEN c.type = 'object' THEN c.value END, '$.access.sensitivity') = 'S1'
		AND COALESCE(json_extract(CASE WHEN c.type = 'object' THEN c.value END, '$.resultSummary'), '') <> ''
		AND json_type(CASE WHEN c.type = 'object' THEN c.value END, '$.withheld') IS NULL`
)

func (d *aiReportDialect) ClearStepContent(ctx context.Context, on database.Queryer, before time.Time) (int64, error) {
	query, args := d.ClearStepContentBefore(before)
	changed, err := on.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return changed.RowsAffected()
}

// ClearStepContentBefore 早于 before 的报告：调查步骤里内容档的结果摘要清空、加「已过保留期」的占位，其余原样（按原顺序重建数组）
func (d *aiReportDialect) ClearStepContentBefore(before time.Time) (string, []any) {
	return `UPDATE ai_reports SET investigation_steps = (
		SELECT json_group_array(json(CASE
			WHEN rd.type = 'object' AND json_type(rd.value, '$.toolCalls') = 'array' THEN json_set(rd.value, '$.toolCalls', json((
				SELECT json_group_array(json(CASE
					WHEN ` + expiredStepCall + ` THEN json_set(c.value, '$.resultSummary', '',
						'$.withheld', json_object('reason', 'expired', 'label', COALESCE(json_extract(c.value, '$.label'), '')))
					WHEN c.type = 'object' THEN c.value
					ELSE json_quote(c.value) END) ORDER BY c.key)
				FROM ` + stepCalls + ` c)))
			WHEN rd.type = 'object' THEN rd.value
			ELSE json_quote(rd.value) END) ORDER BY rd.key)
		FROM ` + stepRounds + ` rd)
	WHERE created_at < ? AND EXISTS (SELECT 1 FROM ` + stepRounds + ` rd, ` + stepCalls + ` c WHERE ` + expiredStepCall + `)`, []any{portable.UTCStamp(before)}
}

func (d *aiReportDialect) ReplaceTrigger(id int64, from, to string) (string, []any) {
	return `UPDATE ai_reports SET trigger = ? WHERE id = ? AND trigger = ?`, []any{to, id, from}
}

// selectAIReportColumns 共用的 SELECT 列列表
const selectAIReportColumns = `SELECT id, incident_id, cluster_id, role, trigger,
	summary, root_cause_analysis, recommendations, similar_incidents,
	investigation_steps, evidence_chain, findings, proposals, requested_by, note,
	incident_severity, incident_members,
	provider_name, model, input_tokens, output_tokens, duration_ms,
	evidence_at, outdated, created_at`

var _ database.AIReportDialect = (*aiReportDialect)(nil)
