package sqlite

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type postmortemDialect struct {
	portable.IncidentPostmortemDialect
}

func (d *postmortemDialect) Upsert(p *database.IncidentPostmortem) (string, []any) {
	return `INSERT INTO incident_postmortems (` + portable.PostmortemColumns + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(incident_id) DO UPDATE SET status = excluded.status, times_json = excluded.times_json, sections_json = excluded.sections_json,
		items_json = excluded.items_json, draft_model = excluded.draft_model, drafted_at = excluded.drafted_at, draft_error = excluded.draft_error,
		updated_at = excluded.updated_at, confirmed_by = excluded.confirmed_by, confirmed_at = excluded.confirmed_at, skip_reason = excluded.skip_reason,
		draft_evidence_at = excluded.draft_evidence_at, draft_report_id = excluded.draft_report_id, edited = excluded.edited`,
		[]any{p.IncidentID, p.ClusterID, p.Status, p.TimesJSON, p.SectionsJSON, p.ItemsJSON, p.DraftModel, portable.OptionalStamp(p.DraftedAt),
			p.DraftError, portable.UTCStamp(p.UpdatedAt), p.ConfirmedBy, portable.OptionalStamp(p.ConfirmedAt), p.SkipReason,
			portable.OptionalStamp(p.DraftEvidenceAt), p.DraftReportID, portable.BoolToInt(p.Edited)}
}

var _ database.IncidentPostmortemDialect = (*postmortemDialect)(nil)
