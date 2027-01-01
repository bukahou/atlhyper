// Package session 网页登录的会话：短期的访问令牌 + 可轮换的刷新令牌，会话记在库里。
//
//   - 访问令牌：JWT（HS256），只带用户与会话编号，有效期短（默认 15 分钟）；每个请求按会话编号读一次库
//     （会话与用户联表、按主键），核对会话没作废、没到期，账号启用中，角色取库里当前的
//   - 刷新令牌：不透明的随机串（atlr_ + 32 字节），库里只存 SHA-256；由网关放进 HttpOnly Cookie，
//     ⛔ 不进响应体、localStorage、日志与审计。每次刷新换一张新的（轮换）
//   - 会话的两个界限：闲置（默认 7 天，每次刷新往后推）与最长（默认 30 天，建会话时定下）
//   - 用过的刷新令牌过了宽限期又出现 = 可能被盗：作废整条会话
//   - 用外部账号登录的，隔几天要回那边确认一次（reconfirm.Schedule）：到了就不续，作废这一条，说明去哪一家重新登录
//   - 作废：退出登录作废当前这条；停用账号、换了口令作废这个用户的全部
//   - 再确认一次身份（Replace）换成新的一条：以前签出的访问令牌跟着旧的一条作废，不会跟着变成「刚确认过」
//
// 对外只有 Manager（Facade）；库的读写经 database.AuthSessionRepository。
package session

import (
	"errors"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/reconfirm"
)

// ReuseGrace 同一张刷新令牌在这么短的间隔里被用两次不算被盗：几个标签页同时打开、或刷新的响应没送到又重试。
// 宽限期内再用照样换一张新的（只在这一次的令牌上开口子，不延长任何界限）
const ReuseGrace = 30 * time.Second

// revokeReconfirm 会话作废的原因（同 database.SessionRevoke*）：该回上游那边确认一次了
const revokeReconfirm = "reconfirm"

// EndedRetention 会话结束（作废或到期）后在库里再留多久：留着只为排查，过了就删（令牌随外键删）
const EndedRetention = 24 * time.Hour

// refreshTokenPrefix 刷新令牌的固定开头（与集群令牌 atlk_、访问令牌 atlp_ 区分）
const refreshTokenPrefix = "atlr_"

// 拒绝的原因（网关据此一律回 401，让页面回到访客；ErrUnavailable 回 503，页面不清登录态）
var (
	// ErrInvalidToken 令牌不认识：格式、签名、算法不对，过期，或没有会话编号（上线前签发的旧令牌）
	ErrInvalidToken = errors.New("令牌无效或已过期")
	// ErrSessionEnded 会话已作废，或过了闲置 / 最长界限
	ErrSessionEnded = errors.New("登录已结束")
	// ErrSessionReplaced 会话刚在同一个浏览器里换成了新的一条（本人又确认了一次身份）：浏览器手里已有、或马上就有新的刷新令牌
	ErrSessionReplaced = errors.New("登录已换成新的一条")
	// ErrTokenReused 用过的刷新令牌过了宽限期又出现：整条会话已作废
	ErrTokenReused = errors.New("刷新令牌被重复使用，这次登录已作废")
	// ErrReconfirm 用外部账号登录的，该回那边确认一次了：这次登录已作废，重新登录就好（去哪一家见 Refused.SignInWith）
	ErrReconfirm = errors.New("要用外部账号重新登录一次")
	// ErrUserInactive 账号已停用、已删除，或不是人的账号
	ErrUserInactive = errors.New("账号已停用或不存在")
	// ErrUnavailable 读写会话失败（库出错）：不是身份无效
	ErrUnavailable = errors.New("暂时无法核对登录")
)

// Refused 刷新被拒：带上那条会话的用户（认得出时），供记审计
type Refused struct {
	Err  error
	User *database.User
	// SignInWith ErrReconfirm 时：用哪一家重新登录（上游名）；那一家不在了、说不准是哪一家时为空
	SignInWith string
}

func (e *Refused) Error() string { return e.Err.Error() }
func (e *Refused) Unwrap() error { return e.Err }

// Config 会话的期限与签名密钥
type Config struct {
	// Secret 访问令牌的签名密钥（MASTER_JWT_SECRET）
	Secret string
	// AccessTTL 访问令牌有效期
	AccessTTL time.Duration
	// IdleTimeout 闲置多久过期（每次刷新往后推）
	IdleTimeout time.Duration
	// MaxLifetime 最长多久必须重新登录
	MaxLifetime time.Duration
	// Reconfirm 用外部账号登录的，隔几天要回那边确认一次；nil = 不管
	Reconfirm *reconfirm.Schedule
	// Now 时钟；nil 用 time.Now
	Now func() time.Time
}

// SignIn 一次刚核对过的登录
type SignIn struct {
	Method string // database.AuthMethodPassword / AuthMethodOIDC
	// Upstream 经哪个上游（上游名）；账号密码登录为空
	Upstream string
	// At 认证的时刻；零值 = 就是现在
	At time.Time
}

// Login 一条核对过的登录：哪个用户、哪一条会话、什么时候认证的
type Login struct {
	User      *database.User
	SessionID string
	// AuthenticatedAt 这次登录是什么时候认证的（登录、之后再确认过身份时）；零值 = 不知道（升级前的会话）
	AuthenticatedAt time.Time
}

// RecentWindow 多久之内认证过算「刚确认过是本人」：能让别人变成某个人的操作（发设定码、给管理员等级）要它
const RecentWindow = 10 * time.Minute

// clockSkew 认证时刻允许比现在晚多少
const clockSkew = time.Minute

// Tokens 一次登录或刷新换来的令牌
type Tokens struct {
	SessionID   string
	AccessToken string
	// AccessTTL 访问令牌还能用多久（交给页面，页面按收到的时刻自己计时，不依赖两边时钟对齐）
	AccessTTL time.Duration
	// RefreshToken 只交给网关写进 Cookie
	RefreshToken string
	// RefreshExpiresAt Cookie 的到期：闲置与最长两个界限里早的那个
	RefreshExpiresAt time.Time
	User             *database.User
}
