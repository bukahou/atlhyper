package portable

func (d *AIOpsIncidentDialect) DeleteRecovery(incidentID string) (string, []any) {
	return `DELETE FROM aiops_incident_recoveries WHERE incident_id = ?`, []any{incidentID}
}

func (d *AIOpsIncidentDialect) SelectRecovery(incidentID string) (string, []any) {
	return `SELECT at, basis FROM aiops_incident_recoveries WHERE incident_id = ?`, []any{incidentID}
}
