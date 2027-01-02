package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type postmortemDialect struct {
	portable.IncidentPostmortemDialect
}

func (d *postmortemDialect) Upsert(p *database.IncidentPostmortem) (string, []any) {
	return `INSERT INTO incident_postmortems (` + portable.PostmortemColumns + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE status = VALUES(status), times_json = VALUES(times_json), sections_json = VALUES(sections_json),
		items_json = VALUES(items_json), draft_model = VALUES(draft_model), drafted_at = VALUES(drafted_at), draft_error = VALUES(draft_error),
		updated_at = VALUES(updated_at), confirmed_by = VALUES(confirmed_by), confirmed_at = VALUES(confirmed_at), skip_reason = VALUES(skip_reason),
		draft_evidence_at = VALUES(draft_evidence_at), draft_report_id = VALUES(draft_report_id), edited = VALUES(edited)`,
		[]any{p.IncidentID, p.ClusterID, p.Status, p.TimesJSON, p.SectionsJSON, p.ItemsJSON, p.DraftModel, portable.OptionalStamp(p.DraftedAt),
			p.DraftError, portable.UTCStamp(p.UpdatedAt), p.ConfirmedBy, portable.OptionalStamp(p.ConfirmedAt), p.SkipReason,
			portable.OptionalStamp(p.DraftEvidenceAt), p.DraftReportID, portable.BoolToInt(p.Edited)}
}

var _ database.IncidentPostmortemDialect = (*postmortemDialect)(nil)
