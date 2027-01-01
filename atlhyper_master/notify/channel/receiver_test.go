package channel_test

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/notify/channel"
	"AtlHyper/atlhyper_master/notify/channel/channeltest"
	"AtlHyper/atlhyper_master/notify/channel/email"
	"AtlHyper/atlhyper_master/notify/channel/slack"
	"AtlHyper/atlhyper_master/store/database"
)

func TestNewReceiverNotifier(t *testing.T) {
	smtpSettings := &database.NotifySMTP{Host: "smtp.example.com", Port: 587, User: "ops@example.com",
		Password: "placeholder-not-a-real-password", TLS: true}
	noPassword := *smtpSettings
	noPassword.Password = ""
	to := email.Config{ToAddresses: []string{"a@example.com"}}.Stored()

	cases := []struct {
		name     string
		receiver *database.NotifyReceiver
		smtp     *database.NotifySMTP
		wantName string
		wantErr  error
	}{
		{"Slack（不需要发件设置）", &database.NotifyReceiver{Type: "slack", Config: slack.Config{WebhookURL: "https://hooks.example.com/services/x"}.Stored()}, nil, "slack", nil},
		{"Slack 没有 Webhook", &database.NotifyReceiver{Type: "slack", Config: slack.Config{}.Stored()}, nil, "", channel.ErrReceiverConfigIncomplete},
		{"Slack 配置解不开（nil）", &database.NotifyReceiver{Type: "slack"}, nil, "", channel.ErrReceiverConfigIncomplete},
		{"邮件", &database.NotifyReceiver{Type: "email", Config: to}, smtpSettings, "email", nil},
		{"邮件没有收件人", &database.NotifyReceiver{Type: "email", Config: email.Config{}.Stored()}, smtpSettings, "", channel.ErrReceiverConfigIncomplete},
		{"邮件配置解不开（nil）", &database.NotifyReceiver{Type: "email"}, smtpSettings, "", channel.ErrReceiverConfigIncomplete},
		{"没有发件设置", &database.NotifyReceiver{Type: "email", Config: to}, nil, "", channel.ErrSMTPNotConfigured},
		{"发件设置缺密码", &database.NotifyReceiver{Type: "email", Config: to}, &noPassword, "", channel.ErrSMTPNotConfigured},
		{"不支持的类型", &database.NotifyReceiver{Type: "dingtalk"}, nil, "", channel.ErrUnsupportedReceiverType},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			notifier, err := channel.NewReceiverNotifier(c.receiver, c.smtp)
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("错误是 %v，期望 %v", err, c.wantErr)
			}
			if c.wantErr == nil && notifier.Name() != c.wantName {
				t.Errorf("发送器是 %q，期望 %q", notifier.Name(), c.wantName)
			}
		})
	}
}

// 发件设置未配置也算「配置不完整」：测试发送与送达记录沿用同一类错误
func TestErrSMTPNotConfigured_IsConfigIncomplete(t *testing.T) {
	if !errors.Is(channel.ErrSMTPNotConfigured, channel.ErrReceiverConfigIncomplete) {
		t.Error("ErrSMTPNotConfigured 应能被识别为 ErrReceiverConfigIncomplete")
	}
}

type fakeSMTPReader struct {
	settings *database.NotifySMTP
	err      error
	calls    int
}

func (f *fakeSMTPReader) Get(context.Context) (*database.NotifySMTP, error) {
	f.calls++
	return f.settings, f.err
}

func TestReceiverSender_ReadsGlobalSMTPOnlyForEmail(t *testing.T) {
	reader := &fakeSMTPReader{}
	sender := channel.NewReceiverSender(reader)
	msg := &channel.Message{Subject: "s", Body: "b"}

	// 邮件 + 未配置：不发送，返回「未配置发件设置」
	err := sender.Send(context.Background(), &database.NotifyReceiver{Type: "email",
		Config: email.Config{ToAddresses: []string{"a@example.com"}}.Stored()}, msg)
	if !errors.Is(err, channel.ErrSMTPNotConfigured) || reader.calls != 1 {
		t.Fatalf("应读一次发件设置并返回未配置，实际 err=%v calls=%d", err, reader.calls)
	}

	// 读发件设置出错：原样返回
	reader.err = errors.New("db down")
	if err := sender.Send(context.Background(), &database.NotifyReceiver{Type: "email",
		Config: email.Config{ToAddresses: []string{"a@example.com"}}.Stored()}, msg); err == nil || errors.Is(err, channel.ErrSMTPNotConfigured) {
		t.Fatalf("读发件设置失败应返回该错误，实际 %v", err)
	}

	// Slack 不读发件设置
	reader.calls = 0
	_ = sender.Send(context.Background(), &database.NotifyReceiver{Type: "slack", Config: slack.Config{}.Stored()}, msg)
	if reader.calls != 0 {
		t.Errorf("Slack 接收人不应读发件设置，实际读了 %d 次", reader.calls)
	}
}

func TestReceiverSecrets(t *testing.T) {
	slack := &database.NotifyReceiver{Type: "slack", Config: slack.Config{WebhookURL: "https://hooks.example.com/services/T000/B000/placeholder"}.Stored()}
	secrets := channel.ReceiverSecrets(slack)
	want := map[string]bool{"https://hooks.example.com/services/T000/B000/placeholder": true, "hooks.example.com": true, "/services/T000/B000/placeholder": true}
	for _, secret := range secrets {
		delete(want, secret)
	}
	if len(want) != 0 {
		t.Errorf("Slack 的凭据应包含完整地址、主机、路径，缺少 %v", want)
	}

	email := &database.NotifyReceiver{Type: "email", Config: email.Config{ToAddresses: []string{"a@example.com"}}.Stored()}
	if got := channel.ReceiverSecrets(email); len(got) != 0 {
		t.Errorf("邮件接收人自身没有凭据（SMTP 密码在全局发件设置里），实际 %v", got)
	}
	if got := channel.ReceiverSecrets(&database.NotifyReceiver{Type: "slack"}); len(got) != 0 {
		t.Errorf("没有配置时不应有凭据，实际 %v", got)
	}
}

// 经接收人发送的失败也带着类别：送达记录与测试发送按它写成话
func TestReceiverSender_KeepsErrorKind(t *testing.T) {
	smtp := channeltest.StartSMTP(t)
	smtp.Refuse(true)
	settings := &database.NotifySMTP{Host: "127.0.0.1", Port: smtp.Port(), User: "ops@example.com", Password: "placeholder-not-a-real-password"}
	receiver := &database.NotifyReceiver{Type: "email", Config: email.Config{ToAddresses: []string{"a@example.com"}}.Stored()}
	for name, c := range map[string]struct {
		settings *database.NotifySMTP
		want     string
	}{"拒收": {settings, channel.SendErrorRejected}, "没配发件服务器": {nil, channel.SendErrorConfig}} {
		err := channel.NewReceiverSender(&fakeSMTPReader{settings: c.settings}).Send(context.Background(), receiver, &channel.Message{Subject: "s", Body: "b"})
		if got := channel.ErrorKindOf(err); got != c.want {
			t.Errorf("%s：%q，应为 %q（%v）", name, got, c.want, err)
		}
	}
}
