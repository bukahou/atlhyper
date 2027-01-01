// SQLite NotifyAlertDialect 实现
package sqlite

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type notifyAlertDialect struct{ portable.NotifyAlertDialect }

func (d *notifyAlertDialect) Upsert(alert *database.NotifyAlert) (string, []any) {
	query := `INSERT INTO alerts (` + portable.NotifyAlertColumns + `)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(fingerprint) DO UPDATE SET
			source = excluded.source, cluster_id = excluded.cluster_id, severity = excluded.severity,
			status = excluded.status, kind = excluded.kind, title = excluded.title, summary = excluded.summary,
			summary_facts = excluded.summary_facts,
			labels = excluded.labels, details = excluded.details,
			starts_at = excluded.starts_at, ends_at = excluded.ends_at, updated_at = excluded.updated_at,
			last_notified_at = excluded.last_notified_at, last_notified_kind = excluded.last_notified_kind,
			last_notified_severity = excluded.last_notified_severity, notify_count = excluded.notify_count,
			suppressed_by = excluded.suppressed_by, silenced_by = excluded.silenced_by,
			reoccurrences = excluded.reoccurrences, reoccur_notified_at = excluded.reoccur_notified_at,
			resolve_held_until = excluded.resolve_held_until, settled_at = excluded.settled_at,
			worsened_at = excluded.worsened_at, first_told_at = excluded.first_told_at,
			change_told_at = excluded.change_told_at`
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
