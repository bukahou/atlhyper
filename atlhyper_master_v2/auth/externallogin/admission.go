package externallogin

import (
	"context"

	"github.com/bukahou/akasha/pkg/idp/account"
)

// admit 第一次来的人，内核建号之前问：只看邮箱信不信得过（没验证过的可以是随便填的）。在不在成员名单里由占住那一行时判
func (m *ExternalLogin) admit(ctx context.Context, id account.UpstreamIdentity) bool {
	visitOf(ctx).newcomer = &id
	return m.emailTrusted(m.nameOfKey(id.Provider), id)
}
