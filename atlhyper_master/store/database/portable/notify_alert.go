// NotifyAlertDialect 里写法通用的语句
package portable

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type NotifyAlertDialect struct{}

const NotifyAlertColumns = `fingerprint, source, cluster_id, severity, status, kind, title, summary, summary_facts, labels, details,
	starts_at, ends_at, updated_at, last_notified_at, last_notified_kind, last_notified_severity,
	notify_count, suppressed_by, silenced_by, reoccurrences, reoccur_notified_at, resolve_held_until, settled_at,
	worsened_at, first_told_at, change_told_at`

func (d *NotifyAlertDialect) SelectByFingerprint(fingerprint string) (string, []any) {
	return "SELECT " + NotifyAlertColumns + " FROM alerts WHERE fingerprint = ?", []any{fingerprint}
}

func (d *NotifyAlertDialect) SelectFiring() (string, []any) {
	return "SELECT " + NotifyAlertColumns + " FROM alerts WHERE status = 'firing' ORDER BY starts_at, fingerprint", nil
}

func (d *NotifyAlertDialect) SelectHeldResolved() (string, []any) {
	return "SELECT " + NotifyAlertColumns + " FROM alerts WHERE status = 'resolved' AND resolve_held_until IS NOT NULL ORDER BY starts_at, fingerprint", nil
}

func (d *NotifyAlertDialect) DeleteResolvedBefore(before time.Time) (string, []any) {
	return "DELETE FROM alerts WHERE status = 'resolved' AND ends_at IS NOT NULL AND ends_at < ?", []any{UTCStamp(before)}
}

func (d *NotifyAlertDialect) ScanRow(rows *sql.Rows) (*database.NotifyAlert, error) {
	alert := &database.NotifyAlert{}
	var labels, details, startsAt, updatedAt string
	var endsAt, lastNotifiedAt, reoccurNotifiedAt, resolveHeldUntil, settledAt, worsenedAt, firstToldAt, changeToldAt sql.NullString
	err := rows.Scan(&alert.Fingerprint, &alert.Source, &alert.ClusterID, &alert.Severity, &alert.Status, &alert.Kind,
		&alert.Title, &alert.Summary, &alert.SummaryFacts, &labels, &details,
		&startsAt, &endsAt, &updatedAt, &lastNotifiedAt, &alert.LastNotifiedKind, &alert.LastNotifiedSeverity,
		&alert.NotifyCount, &alert.SuppressedBy, &alert.SilencedBy,
		&alert.Reoccurrences, &reoccurNotifiedAt, &resolveHeldUntil, &settledAt, &worsenedAt, &firstToldAt, &changeToldAt)
	if err != nil {
		return nil, err
	}
	alert.Labels = jsonColumn{"alerts", alert.Fingerprint, "labels"}.stringMap(labels)
	alert.Details = jsonColumn{"alerts", alert.Fingerprint, "details"}.stringMap(details)
	alert.StartsAt = ParseStamp(startsAt)
	alert.EndsAt = ParseNullableStamp(endsAt)
	alert.UpdatedAt = ParseStamp(updatedAt)
	alert.LastNotifiedAt = ParseNullableStamp(lastNotifiedAt)
	alert.ReoccurNotifiedAt = ParseNullableStamp(reoccurNotifiedAt)
	alert.ResolveHeldUntil = ParseNullableStamp(resolveHeldUntil)
	alert.SettledAt = ParseNullableStamp(settledAt)
	alert.WorsenedAt = ParseNullableStamp(worsenedAt)
	alert.FirstToldAt = ParseNullableStamp(firstToldAt)
	alert.ChangeToldAt = ParseNullableStamp(changeToldAt)
	return alert, nil
}
