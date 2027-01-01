// Package slack 通知渠道：Slack 的 Incoming Webhook
package slack

import (
	_ "embed"
	"net/url"

	"AtlHyper/atlhyper_master/notify/channel"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// Type 存库与接口里的名字
const Type = "slack"

const (
	// maxWebhookLength Webhook 地址最长多少
	maxWebhookLength = 2048
	// bodyLimit 一个文本块的长度上限是 3000 字符，留一点余量；超了整条消息会被拒收
	bodyLimit = 2900
)

// Config 接收人的配置。⛔ 地址整体就是凭据
type Config struct {
	WebhookURL string `json:"webhookUrl"`
}

// Stored 存库的样子
func (c Config) Stored() database.NotifyReceiverConfig { return channel.EncodeConfig(c) }

var (
	//go:embed single.tmpl
	singleTemplate string
	//go:embed group.tmpl
	groupTemplate string
)

func init() {
	channel.Register(channel.Description{
		Type: Type, Order: 1,
		Validate: validateInput, Merge: mergeInput, Show: showConfig,
		Single: singleTemplate, Group: groupTemplate, Format: "markdown", Escape: channel.EscapeControl, BodyLimit: bodyLimit,
		Open: open, Secrets: func(r *database.NotifyReceiver) []string { return channel.URLSecrets(webhookOf(r)) },
	})
}

func webhookOf(receiver *database.NotifyReceiver) string {
	return channel.DecodeConfig[Config](receiver).WebhookURL
}

func validateInput(req *model.NotifyReceiverRequest, required bool) error {
	input := req.Slack
	if input == nil || input.WebhookURL == "" {
		if required {
			return channel.InvalidInput("webhookUrl", model.ProblemRequired, nil, "Slack 接收人必须填写 Webhook 地址")
		}
		return nil
	}
	if len(input.WebhookURL) > maxWebhookLength {
		return channel.InvalidInput("webhookUrl", model.ProblemTooLong, map[string]any{"max": maxWebhookLength}, "Webhook 地址过长")
	}
	// 解析失败的错误原文会带上地址本身：不透出
	parsed, err := url.Parse(input.WebhookURL)
	if err != nil || parsed.Host == "" || model.ContainsControlRune(input.WebhookURL) {
		return channel.InvalidInput("webhookUrl", model.ProblemFormat, nil, "Webhook 地址不是合法的 URL")
	}
	if parsed.Scheme != "https" {
		return channel.InvalidInput("webhookUrl", model.ProblemNotHTTPS, nil, "Webhook 地址必须以 https:// 开头")
	}
	if parsed.User != nil {
		return channel.InvalidInput("webhookUrl", model.ProblemHasCredentials, nil, "Webhook 地址里不能带账号密码")
	}
	return nil
}

// mergeInput 地址留空、不带这一段 = 保持原值
func mergeInput(receiver *database.NotifyReceiver, req *model.NotifyReceiverRequest) database.NotifyReceiverConfig {
	config := channel.DecodeConfig[Config](receiver)
	if req.Slack != nil && req.Slack.WebhookURL != "" {
		config.WebhookURL = req.Slack.WebhookURL
	}
	return config.Stored()
}

func showConfig(receiver *database.NotifyReceiver, item *model.NotifyReceiver) {
	item.Slack = &model.NotifySlackConfig{WebhookConfigured: webhookOf(receiver) != ""}
}

var errNoWebhook = &channel.MissingConfig{Text: "未配置 Webhook 地址", Problem: model.ProblemWebhookMissing, State: model.NotifyReceiverNoWebhook}

func open(receiver *database.NotifyReceiver, _ *database.NotifySMTP) (channel.Notifier, error) {
	webhook := webhookOf(receiver)
	if webhook == "" {
		return nil, errNoWebhook
	}
	return NewNotifier(webhook), nil
}
