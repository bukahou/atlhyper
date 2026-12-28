package operations

import (
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// SignInClock 登录的时刻算不算「刚刚」（auth/session.Manager 满足）
type SignInClock interface {
	// ConfirmedRecently 认证时刻是 at 的登录，算不算刚确认过是本人
	ConfirmedRecently(at time.Time) bool
}

// RecentIdentity 动手的人要刚确认过是本人才放行：能让别人变成某个人、多出一个管理员、或给自己留一条长期的路的几件事用它 ——
// 建号、发设定码、给管理员等级、重新启用管理员（user.go），签服务账号的令牌（service_account_token.go）
type RecentIdentity struct{ clock SignInClock }

// NewRecentIdentity 创建 RecentIdentity
func NewRecentIdentity(clock SignInClock) RecentIdentity { return RecentIdentity{clock: clock} }

// Require 不知道什么时候认证的（升级前的登录、不是网页登录进来的）一律过不了，返回 *model.ReauthRequired，写着怎么确认
func (i RecentIdentity) Require(by model.Operator) error {
	if by.UserID != 0 && i.clock.ConfirmedRecently(by.AuthenticatedAt) {
		return nil
	}
	if by.Kind == database.UserKindSocial {
		return &model.ReauthRequired{Method: model.ReauthExternal, Provider: by.Upstream}
	}
	return &model.ReauthRequired{Method: model.ReauthPassword}
}
