package externallogin

import (
	"context"

	"github.com/bukahou/akasha/pkg/idp/account"
)

// provider 这个上游名是哪一家；不在配置里返回 nil
func (m *ExternalLogin) provider(id string) *Provider {
	for i := range m.cfg.Providers {
		if m.cfg.Providers[i].ID == id {
			return &m.cfg.Providers[i]
		}
	}
	return nil
}

// nameOfKey 身份键 → 上游名（内核在建号、准入那两步只给身份键）
func (m *ExternalLogin) nameOfKey(identityKey string) string {
	for _, p := range m.cfg.Providers {
		if p.IdentityKey == identityKey {
			return p.ID
		}
	}
	return ""
}

// accountsOfUpstreams 几家共用的账号存储：只有建号与哪一家有关，要在新账号上记下上游名
type accountsOfUpstreams struct {
	*socialAccounts
	nameOfKey func(identityKey string) string
}

var _ account.Store = accountsOfUpstreams{}

func (s accountsOfUpstreams) CreateUserWithIdentity(ctx context.Context, u *account.User, fi *account.FederatedIdentity) error {
	one := *s.socialAccounts
	one.upstream = s.nameOfKey(fi.Provider)
	return one.CreateUserWithIdentity(ctx, u, fi)
}
