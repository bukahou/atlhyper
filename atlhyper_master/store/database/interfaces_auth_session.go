// atlhyper_master_v2/database/interfaces_auth_session.go
// 网页登录的会话与刷新令牌：类型、Repository 与 Dialect 接口
package database

import (
	"context"
	"database/sql"
	"time"
)

// AuthSession 一次网页登录（密码或外部身份）。刷新令牌按会话串成一条链，作废会话即作废整条链
type AuthSession struct {
	ID     string
	UserID int64
	Method string // AuthMethodPassword / AuthMethodOIDC
	// AuthenticatedAt 这次登录是什么时候认证的（刷新不改它）；升级前建的会话不知道，为 nil
	AuthenticatedAt *time.Time
	// Upstream 经哪个上游登录（上游名）；账号密码登录与升级前的会话为空
	Upstream string

	CreatedAt  time.Time
	LastUsedAt time.Time // 最近一次刷新
	// IdleExpiresAt 闲置界限：每次刷新往后推，不超过 ExpiresAt
	IdleExpiresAt time.Time
	// ExpiresAt 最长界限：建会话时定下，之后不变
	ExpiresAt time.Time

	RevokedAt    *time.Time
	RevokeReason string // SessionRevoke* 之一；没作废时为空
}

// 登录方式
const (
	AuthMethodPassword = "password"
	AuthMethodOIDC     = "oidc"
)

// 会话作废的原因
const (
	SessionRevokeLogout       = "logout"        // 退出登录
	SessionRevokeReuse        = "reuse"         // 用过的刷新令牌过了宽限期又出现（可能被盗）
	SessionRevokeUserDisabled = "user_disabled" // 账号被停用
	SessionRevokeUserInactive = "user_inactive" // 刷新时发现账号已停用、已删或不是人的账号
	// SessionRevokeCredentials 口令换了，或被管理员收回：他的登录都不算数了
	SessionRevokeCredentials = "credentials"
	// SessionRevokeByOwner 本人退出了别处的登录；SessionRevokeByAdmin 管理员退出了他的全部登录
	SessionRevokeByOwner = "ended_by_owner"
	SessionRevokeByAdmin = "ended_by_admin"
	// SessionRevokeEmailChanged 上游给的邮箱和名单上的对不上了；SessionRevokeSignInReset 管理员换了他的邮箱，或让他重新注册
	SessionRevokeEmailChanged = "email_changed"
	SessionRevokeSignInReset  = "sign_in_reset"
	// SessionRevokeReplaced 本人在这个浏览器里又确认了一次身份，换成了一条新的会话
	SessionRevokeReplaced = "replaced"
)

// AuthRefreshToken 一枚刷新令牌（只有哈希）
type AuthRefreshToken struct {
	Hash       string
	SessionID  string
	ParentHash string // 换掉的上一枚；会话的第一枚为空
	IssuedAt   time.Time
	UsedAt     *time.Time // 拿它换过下一枚的时刻
}

// RefreshTokenUse 按哈希取出的一枚刷新令牌，连同它的会话与用户（删除用户时会话与令牌随外键删除，取不到）
type RefreshTokenUse struct {
	Token   AuthRefreshToken
	Session AuthSession
	User    *User
	// FirstUse 这一次是它第一次被拿来换（之前没用过）；为假时 Token.UsedAt 是第一次用的时刻
	FirstUse bool
}

// RefreshDecision 会话模块看过 RefreshTokenUse 之后的决定，仓库在同一个事务里照做
type RefreshDecision struct {
	// Rotate 写入下一枚令牌（NextHash），会话的最近使用推到 Now、闲置界限推到 IdleExpiresAt
	Rotate        bool
	NextHash      string
	Now           time.Time
	IdleExpiresAt time.Time
	// Revoke 非空：作废整条会话（原因见 SessionRevoke*）
	Revoke string
}

// AuthSessionRepository 网页登录的会话
type AuthSessionRepository interface {
	// Create 建会话并写入第一枚刷新令牌（同一事务）
	Create(ctx context.Context, session *AuthSession, firstTokenHash string) error
	// UseRefreshToken 同一事务里：把这枚令牌记为已用（没用过时）→ 读出令牌、会话与用户 → decide 决定 → 照做。
	// 没有这枚令牌时不调用 decide，返回 (nil, nil)
	UseRefreshToken(ctx context.Context, tokenHash string, now time.Time, decide func(*RefreshTokenUse) RefreshDecision) (*RefreshTokenUse, error)
	// GetWithUser 一条会话与它的用户（访问令牌每次请求的核对：按主键的一条查询）；没有时返回 (nil, nil, nil)
	GetWithUser(ctx context.Context, sessionID string) (*AuthSession, *User, error)
	// RevokeByTokenHash 作废这枚刷新令牌所在的会话（已作废的保持第一次的时间与原因）；revoked = 这次调用把它作废了（之前已作废的为 false）。
	// 没有这枚令牌返回 (nil, false, nil)
	RevokeByTokenHash(ctx context.Context, tokenHash string, at time.Time, reason string) (s *AuthSession, revoked bool, err error)
	// Replace 用 next 换掉 oldID 这一条（同一事务：作废旧的、建新的）；旧的已经不算数了（或不是这个用户的）就什么都不做，返回 false
	Replace(ctx context.Context, oldID string, next *AuthSession, firstTokenHash string) (bool, error)
	// Revoke 作废一条会话；没有、或早就作废的什么都不做
	Revoke(ctx context.Context, sessionID string, at time.Time, reason string) error
	// RevokeOthers 作废这个用户除 keepID 之外还没作废的会话，返回作废了几条
	RevokeOthers(ctx context.Context, userID int64, keepID string, at time.Time, reason string) (int64, error)
	// RevokeCreatedBefore 作废所有人建立得早于 before、还没作废的会话，返回作废了几条
	RevokeCreatedBefore(ctx context.Context, before, at time.Time, reason string) (int64, error)
	// RevokeUser 作废这个用户还没作废的全部会话，返回作废了几条
	RevokeUser(ctx context.Context, userID int64, at time.Time, reason string) (int64, error)
	// DeleteEndedBefore 删除早于 before 就已结束（作废，或闲置 / 最长界限已过）的会话，令牌随外键删；返回删了几条会话
	DeleteEndedBefore(ctx context.Context, before time.Time) (int64, error)
}

// AuthSessionDialect 网页登录会话的 SQL 方言
type AuthSessionDialect interface {
	InsertSession(s *AuthSession) (query string, args []any)
	InsertToken(t AuthRefreshToken) (query string, args []any)
	// MarkTokenUsed 没用过时记下用的时刻（事务里的第一条语句：先拿写锁再读）
	MarkTokenUsed(tokenHash string, at time.Time) (query string, args []any)
	SelectTokenUse(tokenHash string) (query string, args []any)
	// ScanTokenUse 扫描 SelectTokenUse 的一行
	ScanTokenUse(row interface{ Scan(...any) error }) (*RefreshTokenUse, error)
	TouchSession(sessionID string, at, idleExpiresAt time.Time) (query string, args []any)
	RevokeSession(sessionID string, at time.Time, reason string) (query string, args []any)
	SelectSessionWithUser(sessionID string) (query string, args []any)
	ScanSessionWithUser(row interface{ Scan(...any) error }) (*AuthSession, *User, error)
	SelectSessionByTokenHash(tokenHash string) (query string, args []any)
	ScanSession(row interface{ Scan(...any) error }) (*AuthSession, error)
	// RevokeSessionOf 同 RevokeSession，另要求它属于这个用户
	RevokeSessionOf(userID int64, sessionID string, at time.Time, reason string) (query string, args []any)
	RevokeUser(userID int64, at time.Time, reason string) (query string, args []any)
	RevokeOthers(userID int64, keepID string, at time.Time, reason string) (query string, args []any)
	RevokeCreatedBefore(before, at time.Time, reason string) (query string, args []any)
	DeleteEndedBefore(before time.Time) (query string, args []any)
}

// 让 *sql.Row 与 *sql.Rows 都能交给 Scan* 方法
var _ interface{ Scan(...any) error } = (*sql.Row)(nil)
