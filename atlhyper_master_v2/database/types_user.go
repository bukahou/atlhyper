// types_user.go 用户（本地账号、第三方账号、服务账号）与访问令牌。

package database

import "time"

// 账号种类（users.kind）
const (
	UserKindLocal   = "local"   // 本地账号：人，凭口令登录
	UserKindSocial  = "social"  // 第三方账号：人，经外部身份登录；没有口令，可以没有用户名
	UserKindService = "service" // 服务账号：不能登录，只凭访问令牌调用
)

// 账号状态（users.status）
const (
	UserStatusDisabled = 0
	UserStatusActive   = 1
)

// ServiceAccountPasswordHash 服务账号的 password_hash 占位：不是合法的 bcrypt 哈希，任何口令都比对不上
const ServiceAccountPasswordHash = "!service-account-has-no-password"

// User 用户（三种账号共用一张表，Kind 区分）
type User struct {
	ID int64
	// Username 三种账号合在一起不重复；第三方账号多半没有（空串）。⛔ 显示、存「是谁」时不直接用它，用 Label
	Username     string
	PasswordHash string
	DisplayName  string
	Email        string // 第三方账号的是上游的说法：不拿它认人
	Role         int    // 0=Member（与访客同权）, 1=Viewer, 2=Operator, 3=Admin（数值越大权限越高）
	Status       int    // 1=Active, 0=Disabled
	Kind         string // UserKind* 之一
	Upstream     string // 第三方账号经哪个上游登录（上游名）；别的种类为空
	CreatedAt    time.Time
	UpdatedAt    time.Time
	LastLoginAt  *time.Time
	LastLoginIP  string
}

// IsServiceAccount 是否服务账号
func (u *User) IsServiceAccount() bool {
	return u.Kind == UserKindService
}

// IsPerson 是不是人的账号（能登录网页的两种）；种类没写的不算
func (u *User) IsPerson() bool {
	return u.Kind == UserKindLocal || u.Kind == UserKindSocial
}

// APIToken 访问令牌（服务账号用）。库里只有哈希与显示用前缀，明文只在签发时返回一次
type APIToken struct {
	ID          int64
	UserID      int64
	Name        string
	TokenHash   string
	TokenPrefix string
	ExpiresAt   *time.Time // nil = 不过期
	LastUsedAt  *time.Time // nil = 从未使用
	CreatedBy   string     // 签发人的用户名
	CreatedAt   time.Time
	RevokedAt   *time.Time // nil = 未吊销
}

// IsRevoked 是否已吊销
func (t *APIToken) IsRevoked() bool {
	return t.RevokedAt != nil
}

// IsExpired 在 now 这一刻是否已过期（到期的那一刻起即失效）。
// 令牌校验与列表里的状态都按这一条判断
func (t *APIToken) IsExpired(now time.Time) bool {
	return t.ExpiresAt != nil && !now.Before(*t.ExpiresAt)
}
