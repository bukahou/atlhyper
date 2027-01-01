// aiops_incident_stats.go 事件统计：个数、平均时长、复发、各严重度与状态，最常见的主体。

package portable

import "time"

func (d *AIOpsIncidentDialect) CountSince(clusterID string, since time.Time) (string, []any) {
	return `SELECT COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ?` + notExpected,
		[]any{clusterID, UTCStamp(since)}
}

func (d *AIOpsIncidentDialect) CountActiveSince(clusterID string, since time.Time) (string, []any) {
	return `SELECT COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ? AND state IN ('warning', 'incident')` + notExpected,
		[]any{clusterID, UTCStamp(since)}
}

func (d *AIOpsIncidentDialect) AverageDurationSince(clusterID string, since time.Time) (string, []any) {
	return `SELECT AVG(duration_s) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ? AND state = 'stable' AND duration_s > 0 AND close_reason NOT IN ('stale', 'new_usual')` + notExpected,
		[]any{clusterID, UTCStamp(since)}
}

func (d *AIOpsIncidentDialect) CountRecurringSince(clusterID string, since time.Time) (string, []any) {
	return `SELECT COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ? AND recurrence > 0` + notExpected,
		[]any{clusterID, UTCStamp(since)}
}

func (d *AIOpsIncidentDialect) CountBySeveritySince(clusterID string, since time.Time) (string, []any) {
	return `SELECT severity, COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ?` + notExpected + ` GROUP BY severity`,
		[]any{clusterID, UTCStamp(since)}
}

func (d *AIOpsIncidentDialect) CountByStateSince(clusterID string, since time.Time) (string, []any) {
	return `SELECT state, COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ?` + notExpected + ` GROUP BY state`,
		[]any{clusterID, UTCStamp(since)}
}

func (d *AIOpsIncidentDialect) SelectTopSubjects(clusterID string, since time.Time, limit int) (string, []any) {
	return `SELECT subject, COUNT(*) as cnt FROM aiops_incidents
		WHERE cluster_id = ? AND started_at >= ? AND subject != ''` + notExpected + `
		GROUP BY subject ORDER BY cnt DESC LIMIT ?`,
		[]any{clusterID, UTCStamp(since), limit}
}
