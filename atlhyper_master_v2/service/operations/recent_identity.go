package operations

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// SignInClock 登录的时刻算不算「刚刚」（auth/session.Manager 满足）
type SignInClock interface {
	// ConfirmedRecently 认证时刻是 at 的登录，算不算刚确认过是本人
	ConfirmedRecently(at time.Time) bool
}

// RecentIdentity 动手的人要刚确认过是本人才放行：能让别人变成某个人、多出一个管理员、或给自己留一条长期的路的几件事用它 ——
// 发设定码、给管理员等级、重新启用管理员（user.go），加管理员、改别人的邮箱（user_roster.go），签服务账号的令牌（service_account_token.go），改发件服务器（notify_smtp.go，验证码从那里寄）
type RecentIdentity struct {
	clock SignInClock
	// providers 现在开着的几家外部登录的上游名；没开为空
	providers []string
}

// NewRecentIdentity 创建 RecentIdentity；providers 见上
func NewRecentIdentity(clock SignInClock, providers ...string) RecentIdentity {
	return RecentIdentity{clock: clock, providers: providers}
}

// Require 不知道什么时候认证的（升级前的登录、不是网页登录进来的）一律过不了，返回 *model.ReauthRequired，写着怎么确认
func (i RecentIdentity) Require(by model.Operator) error {
	if by.UserID != 0 && i.clock.ConfirmedRecently(by.AuthenticatedAt) {
		return nil
	}
	if by.Kind == database.UserKindSocial {
		return &model.ReauthRequired{Method: model.ReauthExternal, Provider: i.whereToConfirm(by.Upstream)}
	}
	return &model.ReauthRequired{Method: model.ReauthPassword}
}

// whereToConfirm 去这个账号自己的那一家。账号上记着的可能是以前的名字（从旧版本升上来的是主机名，配置里也可能改过）：
// 只开着一家时就去那一家，人还是按上游给的编号认；开着几家时说不准是哪一家，原样交回，页面据此说没有这种登录方式
func (i RecentIdentity) whereToConfirm(recorded string) string {
	if len(i.providers) == 1 {
		return i.providers[0]
	}
	return recorded
}
