package externallogin

import (
	"context"
	"slices"
	"strings"

	"github.com/bukahou/akasha/pkg/idp/account"

	"AtlHyper/atlhyper_master_v2/database"
)

// AllowList 配置里另外限制的谁能来：邮箱在 Emails 里，或邮箱的域名在 Domains 里（都是小写）。两样都空 = 不限制。
// 在里面不等于进得来：还要在成员名单里。只问第一次来的人
type AllowList struct {
	Emails  []string
	Domains []string
}

func (l AllowList) unlimited() bool { return len(l.Emails) == 0 && len(l.Domains) == 0 }

// Allows 这个邮箱在不在里面；没有限制时谁都在
func (l AllowList) Allows(email string) bool {
	email = database.NormalizeEmail(email)
	at := strings.LastIndexByte(email, '@')
	return l.unlimited() || at > 0 && (slices.Contains(l.Emails, email) || slices.Contains(l.Domains, email[at+1:]))
}

// admit 第一次来的人，内核建号之前问：邮箱要信得过（没验证过的可以是随便填的），配置有限制的要在里面。在不在成员名单里由占住那一行时判
func (m *ExternalLogin) admit(ctx context.Context, id account.UpstreamIdentity) bool {
	visitOf(ctx).newcomer = &id
	return m.emailTrusted(m.nameOfKey(id.Provider), id) && m.cfg.Allowed.Allows(id.Email)
}
