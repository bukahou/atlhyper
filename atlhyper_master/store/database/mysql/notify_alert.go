// MySQL NotifyAlertDialect 实现
package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type notifyAlertDialect struct{ portable.NotifyAlertDialect }

func (d *notifyAlertDialect) Upsert(alert *database.NotifyAlert) (string, []any) {
	query := `INSERT INTO alerts (` + portable.NotifyAlertColumns + `)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			source = VALUES(source), cluster_id = VALUES(cluster_id), severity = VALUES(severity),
			status = VALUES(status), kind = VALUES(kind), title = VALUES(title), summary = VALUES(summary),
			summary_facts = VALUES(summary_facts),
			labels = VALUES(labels), details = VALUES(details),
			starts_at = VALUES(starts_at), ends_at = VALUES(ends_at), updated_at = VALUES(updated_at),
			last_notified_at = VALUES(last_notified_at), last_notified_kind = VALUES(last_notified_kind),
			last_notified_severity = VALUES(last_notified_severity), notify_count = VALUES(notify_count),
			suppressed_by = VALUES(suppressed_by), silenced_by = VALUES(silenced_by),
			reoccurrences = VALUES(reoccurrences), reoccur_notified_at = VALUES(reoccur_notified_at),
			resolve_held_until = VALUES(resolve_held_until), settled_at = VALUES(settled_at),
			worsened_at = VALUES(worsened_at), first_told_at = VALUES(first_told_at),
			change_told_at = VALUES(change_told_at)`
	labels, details := alert.Labels, alert.Details
	if labels == nil {
		labels = map[string]string{}
	}
	if details == nil {
		details = map[string]string{}
	}
	return query, []any{
		alert.Fingerprint, alert.Source, alert.ClusterID, alert.Severity, alert.Status, alert.Kind,
		alert.Title, alert.Summary, alert.SummaryFacts, portable.EncodeJSON(labels), portable.EncodeJSON(details),
		portable.UTCStamp(alert.StartsAt), portable.NullableStamp(alert.EndsAt), portable.UTCStamp(alert.UpdatedAt),
		portable.NullableStamp(alert.LastNotifiedAt), alert.LastNotifiedKind, alert.LastNotifiedSeverity,
		alert.NotifyCount, alert.SuppressedBy, alert.SilencedBy,
		alert.Reoccurrences, portable.NullableStamp(alert.ReoccurNotifiedAt), portable.NullableStamp(alert.ResolveHeldUntil), portable.NullableStamp(alert.SettledAt),
		portable.NullableStamp(alert.WorsenedAt), portable.NullableStamp(alert.FirstToldAt), portable.NullableStamp(alert.ChangeToldAt),
	}
}

var _ database.NotifyAlertDialect = (*notifyAlertDialect)(nil)
