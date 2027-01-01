package externallogin

import (
	"slices"
	"strings"

	"github.com/bukahou/akasha/pkg/idp/account"

	"AtlHyper/atlhyper_master/store/database"
)

// emailTrusted 上游这次给的邮箱能不能当成他本人的：上游说验证过，或域名在这一家信任的域名里（Provider.TrustedDomains，
// 逐字比、不含子域名）。没给邮箱的不算。upstream 是上游名。
//
// 有的公司身份系统不说邮箱验证过没有，所以才有后一种；内核把「没说」与「说没验证过」交成同一个样子，这里也分不开：
// 写进信任的域名，就是两种都信
func (m *ExternalLogin) emailTrusted(upstream string, id account.UpstreamIdentity) bool {
	switch {
	case id.Email == "":
		return false
	case id.EmailVerified:
		return true
	}
	p := m.provider(upstream)
	name, domain, _ := strings.Cut(database.NormalizeEmail(id.Email), "@") // 有两个 @ 的，后半截不会是一个域名
	return p != nil && name != "" && slices.Contains(p.TrustedDomains, domain)
}
