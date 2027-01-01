package sqlite

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type accountMailDialect struct{}

// AccountMail 方言没有状态
func (d *Dialect) AccountMail() database.AccountMailDialect { return accountMailDialect{} }

// mailsSent 数这种信寄了几封：因为太多而没有寄的不算
const mailsSent = `SELECT COUNT(*) FROM account_mails WHERE kind = ? AND sent_at > ? AND error_kind <> '` + database.AccountMailHourlyLimit + `'`

func (accountMailDialect) Begin(kind string, at, since time.Time, limit int) (string, []any) {
	return `INSERT INTO account_mails (kind, status, sent_at) SELECT ?, ?, ? WHERE ? <= 0 OR (` + mailsSent + `) < ? RETURNING id`,
		[]any{kind, database.AccountMailSending, utcStamp(at), limit, kind, utcStamp(since), limit}
}

func (accountMailDialect) Finish(id int64, status, errorKind string) (string, []any) {
	return `UPDATE account_mails SET status = ?, error_kind = ? WHERE id = ?`, []any{status, errorKind, id}
}

func (accountMailDialect) CountSince(kind string, since time.Time) (string, []any) {
	return mailsSent, []any{kind, utcStamp(since)}
}

func (accountMailDialect) NoteOverLimit(kind string, at, since time.Time) (string, []any) {
	return `INSERT INTO account_mails (kind, status, error_kind, sent_at) SELECT ?, ?, ?, ?
		WHERE NOT EXISTS (SELECT 1 FROM account_mails WHERE kind = ? AND error_kind = ? AND sent_at > ?)`,
		[]any{kind, database.AccountMailFailed, database.AccountMailHourlyLimit, utcStamp(at), kind, database.AccountMailHourlyLimit, utcStamp(since)}
}

func (accountMailDialect) ListRecent(limit int) (string, []any) {
	return `SELECT id, kind, status, error_kind, sent_at FROM account_mails ORDER BY id DESC LIMIT ?`, []any{limit}
}

func (accountMailDialect) ScanRow(rows *sql.Rows) (database.AccountMail, error) {
	var m database.AccountMail
	var sentAt string
	err := rows.Scan(&m.ID, &m.Kind, &m.Status, &m.ErrorKind, &sentAt)
	m.SentAt = parseStamp(sentAt)
	return m, err
}

func (accountMailDialect) DeleteBefore(before time.Time) (string, []any) {
	return `DELETE FROM account_mails WHERE sent_at < ?`, []any{utcStamp(before)}
}

var _ database.AccountMailDialect = accountMailDialect{}
