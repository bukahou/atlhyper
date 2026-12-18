package sqlite

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type postmortemDialect struct{}

const postmortemColumns = `incident_id, cluster_id, status, times_json, sections_json, items_json, draft_model, drafted_at, draft_error, updated_at, confirmed_by, confirmed_at, skip_reason`

func (d *postmortemDialect) Select(incidentID string) (string, []any) {
	return `SELECT ` + postmortemColumns + ` FROM incident_postmortems WHERE incident_id = ?`, []any{incidentID}
}

func (d *postmortemDialect) Upsert(p *database.IncidentPostmortem) (string, []any) {
	return `INSERT INTO incident_postmortems (` + postmortemColumns + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(incident_id) DO UPDATE SET status = excluded.status, times_json = excluded.times_json, sections_json = excluded.sections_json,
		items_json = excluded.items_json, draft_model = excluded.draft_model, drafted_at = excluded.drafted_at, draft_error = excluded.draft_error,
		updated_at = excluded.updated_at, confirmed_by = excluded.confirmed_by, confirmed_at = excluded.confirmed_at, skip_reason = excluded.skip_reason`,
		[]any{p.IncidentID, p.ClusterID, p.Status, p.TimesJSON, p.SectionsJSON, p.ItemsJSON, p.DraftModel, optionalStamp(p.DraftedAt),
			p.DraftError, utcStamp(p.UpdatedAt), p.ConfirmedBy, optionalStamp(p.ConfirmedAt), p.SkipReason}
}

func (d *postmortemDialect) Statuses(ids []string) (string, []any) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return `SELECT incident_id, status FROM incident_postmortems WHERE incident_id IN (` + strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + `)`, args
}

func (d *postmortemDialect) ScanRow(rows *sql.Rows) (*database.IncidentPostmortem, error) {
	p := &database.IncidentPostmortem{}
	var drafted, updated, confirmed string
	if err := rows.Scan(&p.IncidentID, &p.ClusterID, &p.Status, &p.TimesJSON, &p.SectionsJSON, &p.ItemsJSON, &p.DraftModel, &drafted,
		&p.DraftError, &updated, &p.ConfirmedBy, &confirmed, &p.SkipReason); err != nil {
		return nil, err
	}
	var err error
	if p.UpdatedAt, err = time.Parse(time.RFC3339, updated); err != nil {
		return nil, fmt.Errorf("incident_postmortems.updated_at %q: %w", updated, err)
	}
	if p.DraftedAt, err = parseOptionalStamp(drafted); err != nil {
		return nil, fmt.Errorf("incident_postmortems.drafted_at: %w", err)
	}
	if p.ConfirmedAt, err = parseOptionalStamp(confirmed); err != nil {
		return nil, fmt.Errorf("incident_postmortems.confirmed_at: %w", err)
	}
	return p, nil
}

// optionalStamp 零值时间存空串
func optionalStamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return utcStamp(t)
}

func parseOptionalStamp(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339, s)
}

var _ database.IncidentPostmortemDialect = (*postmortemDialect)(nil)
