package portable

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type NotifyNoticeDialect struct{}

const NotifyNoticeColumns = `id, kind, cluster_id, incident_id, severity, subject, title, details, created_at`

func (d *NotifyNoticeDialect) Insert(n *database.NotifyNotice) (string, []any) {
	details := n.Details
	if details == nil {
		details = map[string]string{}
	}
	return `INSERT INTO notify_notices (` + NotifyNoticeColumns + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		[]any{n.ID, n.Kind, n.ClusterID, n.IncidentID, n.Severity, n.Subject, n.Title, EncodeJSON(details), UTCStamp(n.CreatedAt)}
}

func (d *NotifyNoticeDialect) SelectByID(id string) (string, []any) {
	return "SELECT " + NotifyNoticeColumns + " FROM notify_notices WHERE id = ?", []any{id}
}

func (d *NotifyNoticeDialect) DeleteByID(id string) (string, []any) {
	return "DELETE FROM notify_notices WHERE id = ?", []any{id}
}

func (d *NotifyNoticeDialect) DeleteBefore(before time.Time) (string, []any) {
	return "DELETE FROM notify_notices WHERE created_at < ?", []any{UTCStamp(before)}
}

func (d *NotifyNoticeDialect) ScanRow(row *sql.Row) (*database.NotifyNotice, error) {
	return scanNotifyNotice(row)
}

func (d *NotifyNoticeDialect) ScanRows(rows *sql.Rows) (*database.NotifyNotice, error) {
	return scanNotifyNotice(rows)
}

func scanNotifyNotice(row interface{ Scan(...any) error }) (*database.NotifyNotice, error) {
	n := &database.NotifyNotice{}
	var details, createdAt string
	if err := row.Scan(&n.ID, &n.Kind, &n.ClusterID, &n.IncidentID, &n.Severity, &n.Subject, &n.Title, &details, &createdAt); err != nil {
		return nil, err
	}
	n.Details, n.CreatedAt = jsonColumn{"notify_notices", n.ID, "details"}.stringMap(details), ParseStamp(createdAt)
	return n, nil
}
