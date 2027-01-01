package repo

import (
	"context"
	"slices"

	"AtlHyper/atlhyper_master/store/database"
)

// idsPerQuery 一条查询里最多带几个事件号
const idsPerQuery = 500

// SignalsOf 见 database.AIOpsIncidentRepository
func (r *aiopsIncidentRepo) SignalsOf(ctx context.Context, incidentIDs []string) (map[string][]*database.AIOpsIncidentSignal, error) {
	out := map[string][]*database.AIOpsIncidentSignal{}
	for ids := range slices.Chunk(incidentIDs, idsPerQuery) {
		query, args := r.dialect.SelectSignals(ids...)
		signals, err := r.signals(ctx, query, args)
		if err != nil {
			return nil, err
		}
		for _, s := range signals {
			out[s.IncidentID] = append(out[s.IncidentID], s)
		}
	}
	return out, nil
}

// HavingTimeline 见 database.AIOpsIncidentRepository
func (r *aiopsIncidentRepo) HavingTimeline(ctx context.Context, incidentIDs []string, eventType string) (map[string]bool, error) {
	out := map[string]bool{}
	for ids := range slices.Chunk(incidentIDs, idsPerQuery) {
		args := []any{eventType}
		for _, id := range ids {
			args = append(args, id)
		}
		if err := r.eachID(ctx, "SELECT DISTINCT incident_id FROM aiops_incident_timeline WHERE event_type = ? AND incident_id IN ("+placeholders(len(ids))+")", args, func(id string) { out[id] = true }); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *aiopsIncidentRepo) eachID(ctx context.Context, query string, args []any, take func(string)) error {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		take(id)
	}
	return rows.Err()
}
