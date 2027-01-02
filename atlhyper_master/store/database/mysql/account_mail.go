package mysql

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type accountMailDialect struct{ portable.AccountMailDialect }

// AccountMail 方言没有状态
func (d *Dialect) AccountMail() database.AccountMailDialect { return accountMailDialect{} }

func (accountMailDialect) Begin(ctx context.Context, on database.Queryer, kind string, at, since time.Time, limit int) (int64, error) {
	return writtenID(on.ExecContext(ctx, `INSERT INTO account_mails (kind, status, sent_at) SELECT ?, ?, ? FROM DUAL WHERE ? <= 0 OR (`+portable.MailsSent+`) < ?`,
		kind, database.AccountMailSending, portable.UTCStamp(at), limit, kind, portable.UTCStamp(since), limit))
}

func (accountMailDialect) NoteOverLimit(kind string, at, since time.Time) (string, []any) {
	return `INSERT INTO account_mails (kind, status, error_kind, sent_at) SELECT ?, ?, ?, ? FROM DUAL
		WHERE NOT EXISTS (SELECT 1 FROM account_mails WHERE kind = ? AND error_kind = ? AND sent_at > ?)`,
		[]any{kind, database.AccountMailFailed, database.AccountMailHourlyLimit, portable.UTCStamp(at), kind, database.AccountMailHourlyLimit, portable.UTCStamp(since)}
}

var _ database.AccountMailDialect = accountMailDialect{}
