package accountmail

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bukahou/akasha/pkg/idp/localaccount/messages"

	"AtlHyper/atlhyper_master/notify/notifier/channel"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
)

var log = logger.Module("AccountMail")

// errOverLimit 这种信这一个小时寄得太多，没有寄
var errOverLimit = errors.New("这种信这一个小时寄得太多，没有寄")

// Mailer 给成员寄信（对外 Facade）
type Mailer struct {
	*background
	smtp   channel.SMTPSettingsReader
	sender *channel.ReceiverSender
	log    database.AccountMailRepository
	site   string
	now    func() time.Time
}

// NewMailer 创建 Mailer
func NewMailer(cfg Config) *Mailer {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	delay := cfg.Delay
	if delay == nil {
		delay = unhurriedDelay
	}
	return &Mailer{background: newBackground(delay), smtp: cfg.SMTP, sender: channel.NewReceiverSender(cfg.SMTP), log: cfg.Log, site: cfg.PublicURL, now: now}
}

// Configured 发信设置里配齐了发件服务器没有
func (m *Mailer) Configured(ctx context.Context) (bool, error) {
	settings, err := m.smtp.Get(ctx)
	if err != nil {
		return false, fmt.Errorf("读发信设置: %w", err)
	}
	return settings.Configured(), nil
}

// MessageAvailable 身份内核问现在能不能寄；读不出来的算不能
func (m *Mailer) MessageAvailable(ctx context.Context) bool {
	configured, err := m.Configured(ctx)
	if err != nil {
		log.ErrorContext(ctx, "不知道能不能寄信，这一次不寄", "err", err)
	}
	return configured
}

// HasRoom 这种信这一个小时还寄不寄得了；寄不了时记一行，设置页上看得到。
// 要在让内核发码之前问：发了码再说不寄，信箱里上一封的码已经被新的顶掉了
func (m *Mailer) HasRoom(ctx context.Context, kind Kind) (bool, error) {
	now := m.now()
	sent, err := m.log.CountSince(ctx, string(kind), now.Add(-limitWindow))
	if err != nil {
		return false, fmt.Errorf("数这一个小时寄了几封: %w", err)
	}
	if sent < HourlyLimit {
		return true, nil
	}
	return false, m.noteOverLimit(ctx, kind, now)
}

func (m *Mailer) noteOverLimit(ctx context.Context, kind Kind, now time.Time) error {
	log.WarnContext(ctx, "这种信这一个小时寄得太多，不再寄", "kind", string(kind), "limit", HourlyLimit)
	return m.log.NoteOverLimit(ctx, string(kind), now, now.Add(-limitWindow))
}

// SendMessage 身份内核要寄一封。它写好的文字不用，只取码与收件人，照 WithLetter 标的那种信写。
// 它另外要寄的通知（密码改好了之类）不寄：在我们这里改密码都要先收到一封带码的信，本人已经知道了
func (m *Mailer) SendMessage(ctx context.Context, msg messages.Message) error {
	l, wanted := ctx.Value(letterKey{}).(letter)
	if msg.Notice != "" || msg.Code == "" || !wanted {
		return nil
	}
	return m.post(ctx, l.kind, HourlyLimit, msg.To, m.codeLetter(l, msg.Code, msg.ValidFor), msg.Code)
}

// EmailChanged 管理员把一个注册过的人的邮箱从 was 换成了 now（两个一样 = 让他重新注册）：寄到 was。不让请求等。
// ⛔ 不写新邮箱：旧的那个可能本来就填错了，是别人的
func (m *Mailer) EmailChanged(ctx context.Context, was, now string) {
	m.Later(ctx, "给旧邮箱的通知", func(ctx context.Context) error {
		return m.post(ctx, emailChanged, 0, was, m.changedLetter(was == now))
	})
}

// post 寄一封、记一行。limit 0 = 不限。返回的错误里没有收件人与 secrets
func (m *Mailer) post(ctx context.Context, kind Kind, limit int, to string, message *channel.Message, secrets ...string) error {
	now := m.now()
	id, err := m.log.Begin(ctx, string(kind), now, now.Add(-limitWindow), limit)
	switch {
	case err != nil:
		return fmt.Errorf("记这封信: %w", err)
	case id == 0:
		return errors.Join(errOverLimit, m.noteOverLimit(ctx, kind, now))
	}
	receiver := &database.NotifyReceiver{Type: database.NotifyReceiverEmail, Email: &database.EmailConfig{ToAddresses: []string{to}}}
	sendErr := m.sender.Send(ctx, receiver, message)
	status := database.AccountMailSuccess
	if sendErr != nil {
		status = database.AccountMailFailed
	}
	// 寄一封的时限用完了也要把结果记上
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	if err := m.log.Finish(recordCtx, id, status, channel.ErrorKindOf(sendErr)); err != nil {
		log.ErrorContext(ctx, "信寄成没有没记上", "kind", string(kind), "status", status, "err", err)
	}
	if sendErr != nil {
		return fmt.Errorf("%s 这封信没寄成（%s）: %s", kind, channel.ErrorKindOf(sendErr), channel.ScrubSecrets(sendErr.Error(), append(secrets, to)...))
	}
	return nil
}

// recordTimeout 记寄成没有最多用多久
const recordTimeout = 5 * time.Second
