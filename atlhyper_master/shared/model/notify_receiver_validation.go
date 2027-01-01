// 全局发件设置的输入校验（纯函数）。接收人的见 notify/channel。
//
// ⛔ 错误文案会原样返回给调用方：只说哪一项不对，不回显用户填的 SMTP 密码
package model

import (
	"net/mail"
	"strings"
)

// ValidateNotifySMTP 校验全局发件设置。
//
// requirePassword 为真（库里还没有密码）时密码必填；为假时留空 = 保持原值
func ValidateNotifySMTP(req *UpdateNotifySMTPRequest, requirePassword bool) error {
	switch {
	case req.Host == "":
		return invalidNotify("host", ProblemRequired, nil, "SMTP 主机不能为空")
	case len(req.Host) > maxNotifyMatcherLength || strings.ContainsAny(req.Host, " \t/") || ContainsControlRune(req.Host):
		return invalidNotify("host", ProblemFormat, nil, "SMTP 主机不合法")
	case req.Port < 1 || req.Port > 65535:
		return invalidNotify("port", ProblemOutOfRange, map[string]any{"min": 1, "max": 65535}, "SMTP 端口须在 1–65535 之间")
	case req.User == "":
		return invalidNotify("user", ProblemRequired, nil, "SMTP 账号不能为空")
	case len(req.User) > maxNotifyMatcherLength || ContainsControlRune(req.User):
		return invalidNotify("user", ProblemFormat, nil, "SMTP 账号不合法")
	case requirePassword && req.Password == "":
		return invalidNotify("password", ProblemRequired, nil, "第一次保存发件设置必须填写 SMTP 密码")
	case len(req.Password) > maxNotifySecretLength:
		return invalidNotify("password", ProblemTooLong, map[string]any{"max": maxNotifySecretLength}, "SMTP 密码过长")
	}
	if req.FromAddress != "" && !IsPlainMailAddress(req.FromAddress) {
		return invalidNotify("fromAddress", ProblemFormat, nil, "发件人地址不是合法的邮箱")
	}
	return nil
}

// IsPlainMailAddress 只接受「账号@域名」的纯地址：不带显示名、不带换行（换行能伪造出新的邮件头）
func IsPlainMailAddress(address string) bool {
	if len(address) > maxNotifyMatcherLength || ContainsControlRune(address) {
		return false
	}
	parsed, err := mail.ParseAddress(address)
	return err == nil && parsed.Name == "" && parsed.Address == address
}
