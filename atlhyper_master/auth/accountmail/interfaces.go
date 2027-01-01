// Package accountmail 给成员寄的信：第一次设密码、忘了密码、本人改密码、没有邮箱的补一个，这四种的验证码；管理员改了他的邮箱时给旧邮箱的通知。
//
// 用设置里那一份发件服务器（与通知邮件同一份），没有另一份配置；没配时要寄信的几条路都不开（见 Configured）。
//
//   - mailer.go      寄一封、记一行寄成没有、每种信每小时的上限；身份内核要寄码时走的也是它
//   - background.go  放到请求之外做的事：不让请求等，停机时等它们做完
//   - text.go、text_*.go 信的文字，三种语言
//
// ⛔ 码与收件人不进日志、不进记录；没寄成的错误里也先抹掉
package accountmail

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/channel"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
)

// Kind 哪种信（database.AccountMail*）
type Kind string

const (
	FirstPassword  Kind = database.AccountMailFirstPassword
	ForgotPassword Kind = database.AccountMailForgotPassword
	ChangePassword Kind = database.AccountMailChangePassword
	AddEmail       Kind = database.AccountMailAddEmail
	emailChanged   Kind = database.AccountMailEmailChanged
)

// HourlyLimit 每种验证码信一个小时最多寄几封。分开算：别人不停地替人点「忘了密码」，用不掉新来的人第一次设密码的
const HourlyLimit = 60

// Retention 寄成没有的记录留多久
const Retention = 7 * 24 * time.Hour

// limitWindow HourlyLimit 按多长一段算
const limitWindow = time.Hour

// Config 寄信要的
type Config struct {
	// SMTP 设置里的发件服务器；每寄一封读一次，改了立刻生效
	SMTP channel.SMTPSettingsReader
	Log  database.AccountMailRepository
	// PublicURL 用户打开本系统的地址（MASTER_PUBLIC_URL），写进信里说明是哪一个 AtlHyper；空 = 信里只说 AtlHyper
	PublicURL string
	// Now 时钟；nil 用 time.Now
	Now func() time.Time
	// Delay LaterUnhurried 等多久再开始；nil 随机等 1–5 秒
	Delay func() time.Duration
}

// letter 这次请求要寄的是哪种信、用哪种语言写。身份内核的码只带着用途，「忘了密码」与「本人改密码」在它那里是同一种
type letter struct {
	kind     Kind
	language wording.Language
}

type letterKey struct{}

// WithLetter 在返回的 ctx 上让身份内核寄的码，照这种信、这种语言写。没有标上的一律不寄（见 SendMessage）
func WithLetter(ctx context.Context, kind Kind, language wording.Language) context.Context {
	return context.WithValue(ctx, letterKey{}, letter{kind, language})
}
