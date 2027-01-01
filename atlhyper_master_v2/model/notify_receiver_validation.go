// atlhyper_master_v2/model/notify_receiver_validation.go
// 通知接收人的输入校验（纯函数）。
//
// ⛔ 错误文案会原样返回给调用方：只说哪一项不对，不回显用户填的 Webhook 地址或 SMTP 密码
package model

import (
	"net/mail"
	"net/url"
	"strings"
)

// 接收人的种类（NotifyReceiverRequest.Type）
const (
	NotifyReceiverSlack = "slack"
	NotifyReceiverEmail = "email"
)

// ValidateNotifyReceiver 校验接收人。
//
// requireSecret 为真（新建，或修改时换了类型）时配置必填；为假（修改）时 Webhook 地址留空 = 保持原值，
// 不带 slack / email 段 = 整段配置保持原值
func ValidateNotifyReceiver(req *NotifyReceiverRequest, requireSecret bool) error {
	if err := validateNotifyName(req.Name); err != nil {
		return err
	}
	switch req.Type {
	case NotifyReceiverSlack:
		return validateNotifySlack(req.Slack, requireSecret)
	case NotifyReceiverEmail:
		return validateNotifyEmail(req.Email, requireSecret)
	default:
		return invalidNotify("type", ProblemNotAllowed, nil, "接收人类型须为 slack 或 email")
	}
}

func validateNotifySlack(input *NotifySlackInput, requireSecret bool) error {
	if input == nil || input.WebhookURL == "" {
		if requireSecret {
			return invalidNotify("webhookUrl", ProblemRequired, nil, "Slack 接收人必须填写 Webhook 地址")
		}
		return nil
	}
	if len(input.WebhookURL) > maxNotifyWebhookLength {
		return invalidNotify("webhookUrl", ProblemTooLong, map[string]any{"max": maxNotifyWebhookLength}, "Webhook 地址过长")
	}
	// 解析失败的错误原文会带上地址本身：不透出
	parsed, err := url.Parse(input.WebhookURL)
	if err != nil || parsed.Host == "" || containsControlRune(input.WebhookURL) {
		return invalidNotify("webhookUrl", ProblemFormat, nil, "Webhook 地址不是合法的 URL")
	}
	if parsed.Scheme != "https" {
		return invalidNotify("webhookUrl", ProblemNotHTTPS, nil, "Webhook 地址必须以 https:// 开头")
	}
	if parsed.User != nil {
		return invalidNotify("webhookUrl", ProblemHasCredentials, nil, "Webhook 地址里不能带账号密码")
	}
	return nil
}

// validateNotifyEmail 邮件接收人只有收件人；新建时必须带，修改时不带 = 保持原值
func validateNotifyEmail(input *NotifyEmailInput, requireConfig bool) error {
	if input == nil {
		if requireConfig {
			return invalidNotify("toAddresses", ProblemRequired, nil, "邮件接收人必须填写收件人")
		}
		return nil
	}
	switch {
	case len(input.ToAddresses) == 0:
		return invalidNotify("toAddresses", ProblemRequired, nil, "至少需要一个收件人")
	case len(input.ToAddresses) > maxNotifyRecipients:
		return invalidNotify("toAddresses", ProblemTooMany, map[string]any{"max": maxNotifyRecipients}, "收件人不能超过 %d 个", maxNotifyRecipients)
	}
	for _, recipient := range input.ToAddresses {
		if !isPlainMailAddress(recipient) {
			return invalidNotify("toAddresses", ProblemFormat, nil, "收件人地址不是合法的邮箱")
		}
	}
	return nil
}

// ValidateNotifySMTP 校验全局发件设置。
//
// requirePassword 为真（库里还没有密码）时密码必填；为假时留空 = 保持原值
func ValidateNotifySMTP(req *UpdateNotifySMTPRequest, requirePassword bool) error {
	switch {
	case req.Host == "":
		return invalidNotify("host", ProblemRequired, nil, "SMTP 主机不能为空")
	case len(req.Host) > maxNotifyMatcherLength || strings.ContainsAny(req.Host, " \t/") || containsControlRune(req.Host):
		return invalidNotify("host", ProblemFormat, nil, "SMTP 主机不合法")
	case req.Port < 1 || req.Port > 65535:
		return invalidNotify("port", ProblemOutOfRange, map[string]any{"min": 1, "max": 65535}, "SMTP 端口须在 1–65535 之间")
	case req.User == "":
		return invalidNotify("user", ProblemRequired, nil, "SMTP 账号不能为空")
	case len(req.User) > maxNotifyMatcherLength || containsControlRune(req.User):
		return invalidNotify("user", ProblemFormat, nil, "SMTP 账号不合法")
	case requirePassword && req.Password == "":
		return invalidNotify("password", ProblemRequired, nil, "第一次保存发件设置必须填写 SMTP 密码")
	case len(req.Password) > maxNotifySecretLength:
		return invalidNotify("password", ProblemTooLong, map[string]any{"max": maxNotifySecretLength}, "SMTP 密码过长")
	}
	if req.FromAddress != "" && !isPlainMailAddress(req.FromAddress) {
		return invalidNotify("fromAddress", ProblemFormat, nil, "发件人地址不是合法的邮箱")
	}
	return nil
}

// isPlainMailAddress 只接受「账号@域名」的纯地址：不带显示名、不带换行（换行能伪造出新的邮件头）
func isPlainMailAddress(address string) bool {
	if len(address) > maxNotifyMatcherLength || containsControlRune(address) {
		return false
	}
	parsed, err := mail.ParseAddress(address)
	return err == nil && parsed.Name == "" && parsed.Address == address
}
