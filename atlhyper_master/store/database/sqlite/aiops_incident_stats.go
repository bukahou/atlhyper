// aiops_incident_stats.go 事件统计：个数、平均时长、复发、各严重度与状态，最常见的主体。

package sqlite

import (
	"time"

	"AtlHyper/atlhyper_master/store/database/portable"
)

func (d *aIOpsIncidentDialect) CountSince(clusterID string, since time.Time) (string, []any) {
	return `SELECT COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ?` + notExpected,
		[]any{clusterID, portable.UTCStamp(since)}
}

func (d *aIOpsIncidentDialect) CountActiveSince(clusterID string, since time.Time) (string, []any) {
	return `SELECT COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ? AND state IN ('warning', 'incident')` + notExpected,
		[]any{clusterID, portable.UTCStamp(since)}
}

func (d *aIOpsIncidentDialect) AverageDurationSince(clusterID string, since time.Time) (string, []any) {
	return `SELECT AVG(duration_s) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ? AND state = 'stable' AND duration_s > 0 AND close_reason NOT IN ('stale', 'new_usual')` + notExpected,
		[]any{clusterID, portable.UTCStamp(since)}
}

func (d *aIOpsIncidentDialect) CountRecurringSince(clusterID string, since time.Time) (string, []any) {
	return `SELECT COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ? AND recurrence > 0` + notExpected,
		[]any{clusterID, portable.UTCStamp(since)}
}

func (d *aIOpsIncidentDialect) CountBySeveritySince(clusterID string, since time.Time) (string, []any) {
	return `SELECT severity, COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ?` + notExpected + ` GROUP BY severity`,
		[]any{clusterID, portable.UTCStamp(since)}
}

func (d *aIOpsIncidentDialect) CountByStateSince(clusterID string, since time.Time) (string, []any) {
	return `SELECT state, COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ?` + notExpected + ` GROUP BY state`,
		[]any{clusterID, portable.UTCStamp(since)}
}

func (d *aIOpsIncidentDialect) SelectTopSubjects(clusterID string, since time.Time, limit int) (string, []any) {
	return `SELECT subject, COUNT(*) as cnt FROM aiops_incidents
		WHERE cluster_id = ? AND started_at >= ? AND subject != ''` + notExpected + `
		GROUP BY subject ORDER BY cnt DESC LIMIT ?`,
		[]any{clusterID, portable.UTCStamp(since), limit}
}
