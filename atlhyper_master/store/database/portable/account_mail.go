package portable

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type AccountMailDialect struct{}

// MailsSent 数这种信寄了几封：因为太多而没有寄的不算
const MailsSent = `SELECT COUNT(*) FROM account_mails WHERE kind = ? AND sent_at > ? AND error_kind <> '` + database.AccountMailHourlyLimit + `'`

func (AccountMailDialect) Finish(id int64, status, errorKind string) (string, []any) {
	return `UPDATE account_mails SET status = ?, error_kind = ? WHERE id = ?`, []any{status, errorKind, id}
}

func (AccountMailDialect) CountSince(kind string, since time.Time) (string, []any) {
	return MailsSent, []any{kind, UTCStamp(since)}
}

func (AccountMailDialect) ListRecent(limit int) (string, []any) {
	return `SELECT id, kind, status, error_kind, sent_at FROM account_mails ORDER BY id DESC LIMIT ?`, []any{limit}
}

func (AccountMailDialect) ScanRow(rows *sql.Rows) (database.AccountMail, error) {
	var m database.AccountMail
	var sentAt string
	err := rows.Scan(&m.ID, &m.Kind, &m.Status, &m.ErrorKind, &sentAt)
	m.SentAt = ParseStamp(sentAt)
	return m, err
}

func (AccountMailDialect) DeleteBefore(before time.Time) (string, []any) {
	return `DELETE FROM account_mails WHERE sent_at < ?`, []any{UTCStamp(before)}
}
