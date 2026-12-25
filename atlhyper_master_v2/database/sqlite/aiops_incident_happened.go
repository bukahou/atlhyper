package sqlite

// SetHappened 记下一起事件出了什么事
func (d *aIOpsIncidentDialect) SetHappened(incidentID, happened string) (string, []any) {
	return "UPDATE aiops_incidents SET happened = ? WHERE id = ?", []any{happened, incidentID}
}
