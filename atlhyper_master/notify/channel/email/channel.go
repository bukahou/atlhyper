// Package email 通知渠道：邮件。发件服务器是全局的一份设置（database.NotifySMTP），接收人只有收件人
package email

import (
	_ "embed"

	"AtlHyper/atlhyper_master/notify/channel"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// Type 存库与接口里的名字
const Type = "email"

// maxRecipients 一个接收人最多几个收件人
const maxRecipients = 50

// Config 接收人的配置：只有收件人
type Config struct {
	ToAddresses []string `json:"toAddresses"`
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
		Type: Type, Order: 2,
		Validate: validateInput, Merge: mergeInput, Show: showConfig,
		Single: singleTemplate, Group: groupTemplate, Format: "text",
		UsesMailServer: true, Open: open,
	})
}

// ReceiverOf 寄到这几个地址的接收人，不存库（给成员寄信用）
func ReceiverOf(addresses ...string) *database.NotifyReceiver {
	return &database.NotifyReceiver{Type: Type, Config: Config{ToAddresses: addresses}.Stored()}
}

// validateInput 新建时必须带，修改时不带 = 保持原值
func validateInput(req *model.NotifyReceiverRequest, required bool) error {
	input := req.Email
	if input == nil {
		if required {
			return channel.InvalidInput("toAddresses", model.ProblemRequired, nil, "邮件接收人必须填写收件人")
		}
		return nil
	}
	switch {
	case len(input.ToAddresses) == 0:
		return channel.InvalidInput("toAddresses", model.ProblemRequired, nil, "至少需要一个收件人")
	case len(input.ToAddresses) > maxRecipients:
		return channel.InvalidInput("toAddresses", model.ProblemTooMany, map[string]any{"max": maxRecipients}, "收件人不能超过 %d 个", maxRecipients)
	}
	for _, recipient := range input.ToAddresses {
		if !model.IsPlainMailAddress(recipient) {
			return channel.InvalidInput("toAddresses", model.ProblemFormat, nil, "收件人地址不是合法的邮箱")
		}
	}
	return nil
}

func mergeInput(receiver *database.NotifyReceiver, req *model.NotifyReceiverRequest) database.NotifyReceiverConfig {
	config := channel.DecodeConfig[Config](receiver)
	if req.Email != nil {
		config.ToAddresses = req.Email.ToAddresses
	}
	return config.Stored()
}

func showConfig(receiver *database.NotifyReceiver, item *model.NotifyReceiver) {
	shown := &model.NotifyEmailConfig{ToAddresses: []string{}}
	if to := channel.DecodeConfig[Config](receiver).ToAddresses; to != nil {
		shown.ToAddresses = to
	}
	item.Email = shown
}

var errNoRecipients = &channel.MissingConfig{Text: "未配置收件人", Problem: model.ProblemToMissing, State: model.NotifyReceiverNoRecipients}

func open(receiver *database.NotifyReceiver, mailServer *database.NotifySMTP) (channel.Notifier, error) {
	to := channel.DecodeConfig[Config](receiver).ToAddresses
	if len(to) == 0 {
		return nil, errNoRecipients
	}
	if !mailServer.Configured() {
		return nil, channel.ErrSMTPNotConfigured
	}
	return NewNotifier(SendConfig{
		SMTPHost:     mailServer.Host,
		SMTPPort:     mailServer.Port,
		SMTPUser:     mailServer.User,
		SMTPPassword: mailServer.Password,
		UseTLS:       mailServer.TLS,
		FromAddress:  mailServer.FromAddress,
		ToAddresses:  to,
	}), nil
}
