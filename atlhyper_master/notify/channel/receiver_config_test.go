package channel_test

import (
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/notify/channel"
	_ "AtlHyper/atlhyper_master/notify/channel/channels" // 登记各种通知渠道
	"AtlHyper/atlhyper_master/shared/model"
)

func slackRequest(webhookURL string) *model.NotifyReceiverRequest {
	return &model.NotifyReceiverRequest{Name: "值班频道", Type: "slack", Slack: &model.NotifySlackInput{WebhookURL: webhookURL}}
}

func emailRequest(change func(*model.NotifyEmailInput)) *model.NotifyReceiverRequest {
	email := &model.NotifyEmailInput{ToAddresses: []string{"a@example.com"}}
	if change != nil {
		change(email)
	}
	return &model.NotifyReceiverRequest{Name: "运维邮件", Type: "email", Email: email}
}

func TestValidateReceiver(t *testing.T) {
	cases := []struct {
		name          string
		req           *model.NotifyReceiverRequest
		requireSecret bool
		wantOK        bool
	}{
		{"Slack", slackRequest("https://hooks.example.com/services/T000/B000/placeholder"), true, true},
		{"Slack：只接受 https", slackRequest("http://hooks.example.com/services/x"), true, false},
		{"Slack：不是 URL", slackRequest("hooks.example.com/services/x"), true, false},
		{"Slack：没有主机", slackRequest("https:///services/x"), true, false},
		{"Slack：地址里带账号密码", slackRequest("https://user:pw@hooks.example.com/x"), true, false},
		{"Slack：新建时必须有地址", slackRequest(""), true, false},
		{"Slack：更新时留空 = 保持原值", slackRequest(""), false, true},
		{"Slack：更新时不带 slack 段", &model.NotifyReceiverRequest{Name: "值班频道", Type: "slack"}, false, true},
		{"名称为空", &model.NotifyReceiverRequest{Name: "  ", Type: "slack", Slack: &model.NotifySlackInput{WebhookURL: "https://hooks.example.com/x"}}, true, false},
		{"名称过长", &model.NotifyReceiverRequest{Name: strings.Repeat("长", 65), Type: "slack", Slack: &model.NotifySlackInput{WebhookURL: "https://hooks.example.com/x"}}, true, false},
		{"类型不支持", &model.NotifyReceiverRequest{Name: "钉钉", Type: "dingtalk"}, true, false},
		{"邮件", emailRequest(nil), true, true},
		{"邮件：没有收件人", emailRequest(func(e *model.NotifyEmailInput) { e.ToAddresses = nil }), true, false},
		{"邮件：收件人不是邮箱", emailRequest(func(e *model.NotifyEmailInput) { e.ToAddresses = []string{"not-an-address"} }), true, false},
		{"邮件：收件人里夹带换行（伪造邮件头）", emailRequest(func(e *model.NotifyEmailInput) { e.ToAddresses = []string{"a@example.com\r\nBcc: b@example.com"} }), true, false},
		{"邮件：收件人超过上限", emailRequest(func(e *model.NotifyEmailInput) {
			e.ToAddresses = make([]string, 51)
			for i := range e.ToAddresses {
				e.ToAddresses[i] = "a@example.com"
			}
		}), true, false},
		{"邮件：新建时不带 email 段", &model.NotifyReceiverRequest{Name: "运维邮件", Type: "email"}, true, false},
		{"邮件：更新时不带 email 段 = 保持原值", &model.NotifyReceiverRequest{Name: "运维邮件", Type: "email"}, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := channel.ValidateReceiver(c.req, c.requireSecret)
			if (err == nil) != c.wantOK {
				t.Fatalf("err = %v，期望通过 = %v", err, c.wantOK)
			}
			if err != nil && !errors.Is(err, model.ErrInvalidNotifyInput) {
				t.Errorf("校验错误应是 ErrInvalidNotifyInput，实际 %v", err)
			}
		})
	}
}

// 校验失败的文案会原样返回给调用方：里面不能带用户填的 Webhook 地址或密码
func TestValidateReceiver_ErrorsDoNotEchoSecrets(t *testing.T) {
	const badWebhook = "http://hooks.example.com/services/T000/B000/placeholder-not-real"
	err := channel.ValidateReceiver(slackRequest(badWebhook), true)
	if err == nil || strings.Contains(err.Error(), "placeholder-not-real") || strings.Contains(err.Error(), "hooks.example.com") {
		t.Errorf("错误文案不应回显 Webhook 地址: %v", err)
	}
}
