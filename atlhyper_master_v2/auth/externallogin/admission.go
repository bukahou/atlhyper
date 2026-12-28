package externallogin

import (
	"context"
	"slices"
	"strings"

	"github.com/bukahou/akasha/pkg/idp/account"
)

// AllowList 谁能第一次登录建号：邮箱在 Emails 里，或邮箱的域名在 Domains 里（都是小写）。两样都空 = 谁都能。
// 只问新来的人；已经有账号的要挡在外面，停用他的账号
type AllowList struct {
	Emails  []string
	Domains []string
}

// admit 按名单判断时邮箱要上游说验证过：没验证过的可以是随便填的
func (l AllowList) admit(_ context.Context, id account.UpstreamIdentity) bool {
	if len(l.Emails) == 0 && len(l.Domains) == 0 {
		return true
	}
	email := strings.ToLower(id.Email)
	at := strings.LastIndexByte(email, '@')
	if !id.EmailVerified || at <= 0 {
		return false
	}
	return slices.Contains(l.Emails, email) || slices.Contains(l.Domains, email[at+1:])
}
