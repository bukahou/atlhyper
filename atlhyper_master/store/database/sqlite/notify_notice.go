package sqlite

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type notifyNoticeDialect struct{}

const notifyNoticeColumns = `id, kind, cluster_id, incident_id, severity, subject, title, details, created_at`

func (d *Dialect) NotifyNotice() database.NotifyNoticeDialect { return &notifyNoticeDialect{} }

func (d *notifyNoticeDialect) Insert(n *database.NotifyNotice) (string, []any) {
	details := n.Details
	if details == nil {
		details = map[string]string{}
	}
	return `INSERT INTO notify_notices (` + notifyNoticeColumns + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		[]any{n.ID, n.Kind, n.ClusterID, n.IncidentID, n.Severity, n.Subject, n.Title, encodeJSON(details), portable.UTCStamp(n.CreatedAt)}
}

func (d *notifyNoticeDialect) SelectByID(id string) (string, []any) {
	return "SELECT " + notifyNoticeColumns + " FROM notify_notices WHERE id = ?", []any{id}
}

// SelectUndelivered 送达记录的指纹是「notice:编号」（alert.NoticeFingerprint）
func (d *notifyNoticeDialect) SelectUndelivered(kind string) (string, []any) {
	return `SELECT ` + notifyNoticeColumns + ` FROM notify_notices n WHERE kind = ?
		AND NOT EXISTS (SELECT 1 FROM notify_deliveries d WHERE d.fingerprint = 'notice:' || n.id) ORDER BY created_at, id`, []any{kind}
}

func (d *notifyNoticeDialect) DeleteByID(id string) (string, []any) {
	return "DELETE FROM notify_notices WHERE id = ?", []any{id}
}

func (d *notifyNoticeDialect) DeleteBefore(before time.Time) (string, []any) {
	return "DELETE FROM notify_notices WHERE created_at < ?", []any{portable.UTCStamp(before)}
}

func (d *notifyNoticeDialect) ScanRow(row *sql.Row) (*database.NotifyNotice, error) {
	return scanNotifyNotice(row)
}

func (d *notifyNoticeDialect) ScanRows(rows *sql.Rows) (*database.NotifyNotice, error) {
	return scanNotifyNotice(rows)
}

func scanNotifyNotice(row interface{ Scan(...any) error }) (*database.NotifyNotice, error) {
	n := &database.NotifyNotice{}
	var details, createdAt string
	if err := row.Scan(&n.ID, &n.Kind, &n.ClusterID, &n.IncidentID, &n.Severity, &n.Subject, &n.Title, &details, &createdAt); err != nil {
		return nil, err
	}
	n.Details, n.CreatedAt = jsonColumn{"notify_notices", n.ID, "details"}.stringMap(details), portable.ParseStamp(createdAt)
	return n, nil
}

var _ database.NotifyNoticeDialect = (*notifyNoticeDialect)(nil)
