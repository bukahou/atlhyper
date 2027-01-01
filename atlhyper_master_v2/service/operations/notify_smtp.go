// atlhyper_master_v2/service/operations/notify_smtp.go
// OpsNotify 实现 — 全局发件设置的写入
//
// ⛔ SMTP 密码不写日志；校验错误的文案不回显它
package operations

import (
	"context"
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// UpdateNotifySMTP 整体替换全局发件设置。
//
// 登录的验证码也从这里寄，换掉它就能收下任何人的码：by 要刚确认过是本人（*model.ReauthRequired）。
// 密码留空 = 保持库里的原值；库里还没有密码、或换了服务器（主机、端口、加密方式）时必须填写。
// 由部署配置给的改不了 → database.ErrNotifySMTPDeployed：先于别的核对，不让人确认完是本人才知道改不了。
// 输入不合规 → model.ErrInvalidNotifyInput
func (s *NotifyService) UpdateNotifySMTP(ctx context.Context, by model.Operator, req *model.UpdateNotifySMTPRequest) error {
	existing, err := s.repos.SMTP.Get(ctx)
	if existing != nil && existing.Deployed {
		return database.ErrNotifySMTPDeployed
	}
	if err := s.identity.Require(by); err != nil {
		return err
	}
	if err != nil {
		return err
	}
	storedPassword := ""
	if existing != nil {
		storedPassword = existing.Password
	}

	trimmed := *req
	trimmed.Host, trimmed.User, trimmed.FromAddress = strings.TrimSpace(req.Host), strings.TrimSpace(req.User), strings.TrimSpace(req.FromAddress)
	if err := model.ValidateNotifySMTP(&trimmed, storedPassword == ""); err != nil {
		return err
	}

	password := trimmed.Password
	if password == "" {
		was, now := model.MailDestination(existing.Host, existing.Port, existing.TLS), model.MailDestination(trimmed.Host, trimmed.Port, trimmed.TLS)
		if !was.SameAs(now) {
			return model.NewInputProblem(model.ErrInvalidNotifyInput, "password", model.ProblemSecretAgain, nil, "换了发件服务器，密码要重新填")
		}
		password = storedPassword
	}
	settings := &database.NotifySMTP{
		Host: trimmed.Host, Port: trimmed.Port, User: trimmed.User, Password: password,
		TLS: trimmed.TLS, FromAddress: trimmed.FromAddress,
	}
	if err := s.repos.SMTP.Save(ctx, settings); err != nil {
		return err
	}
	notifyLog.Info("发件设置已保存", "host", settings.Host, "port", settings.Port, "passwordChanged", trimmed.Password != "")
	return nil
}
