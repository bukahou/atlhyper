package portable

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type IncidentPostmortemDialect struct{}

const PostmortemColumns = `incident_id, cluster_id, status, times_json, sections_json, items_json, draft_model, drafted_at, draft_error, updated_at, confirmed_by, confirmed_at, skip_reason, draft_evidence_at, draft_report_id, edited`

func (d *IncidentPostmortemDialect) Select(incidentID string) (string, []any) {
	return `SELECT ` + PostmortemColumns + ` FROM incident_postmortems WHERE incident_id = ?`, []any{incidentID}
}

func (d *IncidentPostmortemDialect) Statuses(ids []string) (string, []any) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return `SELECT incident_id, status FROM incident_postmortems WHERE incident_id IN (` + strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + `)`, args
}

func (d *IncidentPostmortemDialect) ScanRow(rows *sql.Rows) (*database.IncidentPostmortem, error) {
	p := &database.IncidentPostmortem{}
	var drafted, updated, confirmed, evidence string
	var edited int
	if err := rows.Scan(&p.IncidentID, &p.ClusterID, &p.Status, &p.TimesJSON, &p.SectionsJSON, &p.ItemsJSON, &p.DraftModel, &drafted,
		&p.DraftError, &updated, &p.ConfirmedBy, &confirmed, &p.SkipReason, &evidence, &p.DraftReportID, &edited); err != nil {
		return nil, err
	}
	var err error
	if p.UpdatedAt, err = time.Parse(time.RFC3339, updated); err != nil {
		return nil, fmt.Errorf("incident_postmortems.updated_at %q: %w", updated, err)
	}
	if p.DraftedAt, err = ParseOptionalStamp(drafted); err != nil {
		return nil, fmt.Errorf("incident_postmortems.drafted_at: %w", err)
	}
	if p.ConfirmedAt, err = ParseOptionalStamp(confirmed); err != nil {
		return nil, fmt.Errorf("incident_postmortems.confirmed_at: %w", err)
	}
	if p.DraftEvidenceAt, err = ParseOptionalStamp(evidence); err != nil {
		return nil, fmt.Errorf("incident_postmortems.draft_evidence_at: %w", err)
	}
	p.Edited = edited != 0
	return p, nil
}
