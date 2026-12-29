package externallogin

import "github.com/bukahou/akasha/pkg/idp/account"

// emailTrusted 上游这次给的邮箱信不信：能不能拿它去名单里找人。⛔ 要判断的地方都调它，不各自看 EmailVerified
func (m *ExternalLogin) emailTrusted(_ string, id account.UpstreamIdentity) bool {
	return id.EmailVerified
}
