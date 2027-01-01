// 按接收人创建发送器
package channel

import (
	"context"
	"errors"
	"fmt"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// ErrReceiverConfigIncomplete 接收人的配置缺少必填项（含配置解密失败后为空的情况）；缺的是哪一样见 MissingConfig
var ErrReceiverConfigIncomplete = errors.New("接收人配置不完整")

// ErrUnsupportedReceiverType 没有登记过的接收人类型
var ErrUnsupportedReceiverType = errors.New("不支持的接收人类型")

// MissingConfig 缺了一样，发不了（也算 ErrReceiverConfigIncomplete）。两处接口各有自己的短码
type MissingConfig struct {
	Text    string // 缺的是什么，写给人看
	Problem string // 测试发送的接口给的（model.Problem…）
	State   string // 「现在会通知什么」里给的（model.NotifyReceiver…）
}

func (m *MissingConfig) Error() string { return ErrReceiverConfigIncomplete.Error() + "：" + m.Text }
func (m *MissingConfig) Unwrap() error { return ErrReceiverConfigIncomplete }

// ErrSMTPNotConfigured 要用的全局发件设置还没配齐
var ErrSMTPNotConfigured = &MissingConfig{Text: "未配置发件设置（通知设置 → 接收人 → 邮件发件设置）", Problem: model.ProblemSMTPMissing, State: model.NotifyReceiverNoSMTP}

// SMTPSettingsReader 读全局发件设置。没有设置时返回 (nil, nil)
type SMTPSettingsReader interface {
	Get(ctx context.Context) (*database.NotifySMTP, error)
}

// NewReceiverNotifier 按接收人的类型与配置创建发送器。
// 要用全局发件设置的那几种才看 smtpSettings，别的可传 nil。
// 错误信息只说明缺什么，不带配置内容
func NewReceiverNotifier(receiver *database.NotifyReceiver, smtpSettings *database.NotifySMTP) (Notifier, error) {
	d, ok := DescriptionOf(receiver.Type)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedReceiverType, receiver.Type)
	}
	return d.Open(receiver, smtpSettings)
}

// ReceiverSender 把消息发给一个接收人：按它的类型与配置创建发送器并发送。
// 要用全局发件设置的，每次发送时读一次（单行，读取很轻），改完设置立即生效。
//
// 返回的错误已经去掉凭据（Webhook 地址、发件设置里的），可以直接写日志与送达记录；带着失败的类别（SendError）
type ReceiverSender struct {
	smtp SMTPSettingsReader
}

// NewReceiverSender 创建 ReceiverSender
func NewReceiverSender(smtp SMTPSettingsReader) *ReceiverSender {
	return &ReceiverSender{smtp: smtp}
}

// Send 发送一条消息
func (s *ReceiverSender) Send(ctx context.Context, receiver *database.NotifyReceiver, msg *Message) error {
	var smtpSettings *database.NotifySMTP
	if d, _ := DescriptionOf(receiver.Type); d.UsesMailServer {
		settings, err := s.smtp.Get(ctx)
		if err != nil {
			return fmt.Errorf("读取发件设置失败: %w", err)
		}
		smtpSettings = settings
	}
	notifier, err := NewReceiverNotifier(receiver, smtpSettings)
	if err != nil {
		return SendFailure(SendErrorConfig, err)
	}
	if err := notifier.Send(ctx, msg); err != nil {
		secrets := append(ReceiverSecrets(receiver), smtpSecrets(smtpSettings)...)
		return SendFailure(ErrorKindOf(err), errors.New(ScrubSecrets(err.Error(), secrets...)))
	}
	return nil
}
