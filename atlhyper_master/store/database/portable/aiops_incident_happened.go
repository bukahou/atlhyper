package portable

import "strings"

// SetHappened 记下一起事件出了什么事
func (d *AIOpsIncidentDialect) SetHappened(incidentID, happened string) (string, []any) {
	return "UPDATE aiops_incidents SET happened = ? WHERE id = ?", []any{happened, incidentID}
}

func (d *AIOpsIncidentDialect) SelectSignals(incidentIDs ...string) (string, []any) {
	args := make([]any, len(incidentIDs))
	for i, id := range incidentIDs {
		args[i] = id
	}
	return `SELECT incident_id, entity_key, metric, first_seen, last_seen, hits, max_score, detail, reason, model_detail, usual, memory
		FROM aiops_incident_signals WHERE incident_id IN (?` + strings.Repeat(", ?", max(0, len(incidentIDs)-1)) + `) ORDER BY max_score DESC, metric, entity_key`, args
}
