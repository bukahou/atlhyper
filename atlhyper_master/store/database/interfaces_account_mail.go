// interfaces_account_mail.go 给成员寄的信寄成没有（auth/accountmail）。

package database

import (
	"context"
	"database/sql"
	"time"
)

// AccountMail.Kind 哪种信。接口规格的枚举与之核对
const (
	AccountMailFirstPassword  = "first_password"  // 第一次设密码的验证码
	AccountMailForgotPassword = "forgot_password" // 忘了密码的
	AccountMailChangePassword = "change_password" // 本人改密码的
	AccountMailAddEmail       = "add_email"       // 没有邮箱的账号补一个的
	AccountMailEmailChanged   = "email_changed"   // 管理员改了他的邮箱，寄给旧邮箱的通知
)

// AccountMail.Status
const (
	AccountMailSending = "sending" // 正在寄；主控在这期间停了的也留在这一种
	AccountMailSuccess = "success"
	AccountMailFailed  = "failed"
)

// AccountMailHourlyLimit AccountMail.ErrorKind：这一个小时这种信寄得太多，没有寄。其余的取值同通知的投递记录（channel.SendError*）
const AccountMailHourlyLimit = "hourly_limit"

// AccountMail 一封给成员的信；⛔ 不记寄给谁、码是什么
type AccountMail struct {
	ID        int64
	Kind      string
	Status    string
	ErrorKind string
	SentAt    time.Time
}

// AccountMailRepository 给成员寄的信的记录
type AccountMailRepository interface {
	// Begin 记一封正要寄的，返回编号。limit > 0 时，这种信在 since 之后已经寄了 limit 封（没寄成的也算）就不记、返回 0：
	// 数与记是同一条语句，同时来的几封不会一起放过
	Begin(ctx context.Context, kind string, at, since time.Time, limit int) (int64, error)
	Finish(ctx context.Context, id int64, status, errorKind string) error
	// CountSince 这种信在 since 之后寄了几封，数法同 Begin
	CountSince(ctx context.Context, kind string, since time.Time) (int, error)
	// NoteOverLimit 因为太多没有寄，记一行；since 之后已经记过一行的不再记
	NoteOverLimit(ctx context.Context, kind string, at, since time.Time) error
	// ListRecent 最近的几封，新的在前
	ListRecent(ctx context.Context, limit int) ([]AccountMail, error)
	DeleteBefore(ctx context.Context, before time.Time) (int64, error)
}

// AccountMailDialect 给成员寄的信的 SQL 方言
type AccountMailDialect interface {
	// Begin 返回新的编号；到了上限时一行都不写、返回 0。数与写在一句里
	Begin(ctx context.Context, on Queryer, kind string, at, since time.Time, limit int) (int64, error)
	Finish(id int64, status, errorKind string) (query string, args []any)
	CountSince(kind string, since time.Time) (query string, args []any)
	NoteOverLimit(kind string, at, since time.Time) (query string, args []any)
	ListRecent(limit int) (query string, args []any)
	ScanRow(rows *sql.Rows) (AccountMail, error)
	DeleteBefore(before time.Time) (query string, args []any)
}
