// types_user.go 用户（本地账号、第三方账号、服务账号）与访问令牌。

package database

import "time"

// 账号种类（users.kind）
const (
	UserKindLocal   = "local"   // 本地账号：人，凭口令登录
	UserKindSocial  = "social"  // 第三方账号：人，经外部身份登录；没有口令，可以没有用户名
	UserKindService = "service" // 服务账号：不能登录，只凭访问令牌调用
)

// 账号状态（users.status）。每次请求只看它，⛔ 不把名单另算一遍：不在名单 = 那一行已经删了
const (
	UserStatusDisabled = 0
	UserStatusActive   = 1
)

// UserRoleAdmin 最高的等级：能管用户（至少留一个启用中的，见 UserRepository.ChangeRole）
const UserRoleAdmin = 3

// ServiceAccountPasswordHash 服务账号的 password_hash 占位（这一列不许空）：不是哈希，任何口令都比对不上。
// 本地账号的口令在身份内核的表里（idp_local_passwords），第三方账号没有口令：这两种的这一列都是空串
const ServiceAccountPasswordHash = "!service-account-has-no-password"

// User 用户（三种账号共用一张表，Kind 区分）
type User struct {
	ID int64
	// Username 三种账号合在一起不重复；人可以没有（空串）。⛔ 显示、存「是谁」时不直接用它，用 Label
	Username    string
	DisplayName string
	// Email 人的：成员名单上的邮箱，写法见 NormalizeEmail，人与人之间不重复；没有为空串。上游给的那个另看 SocialProfile
	Email string
	// EmailVerified 本地账号能不能拿这个邮箱登录、收验证码：本人证明过是他的，或它就是他唯一的登录名（没有账号名、凭注册链接来的）
	EmailVerified bool
	Role          int    // 0=Member（与访客同权）, 1=Viewer, 2=Operator, 3=Admin（数值越大权限越高）
	Status        int    // UserStatus* 之一
	Kind          string // UserKind* 之一
	Upstream      string // 第三方账号经哪个上游登录（上游名）；别的种类为空
	CreatedAt     time.Time
	UpdatedAt     time.Time
	LastLoginAt   *time.Time
	LastLoginIP   string
	// RegisteredAt 什么时候注册的：设了第一个密码，或第一次用外部账号登录。nil = 加进了名单、还没注册；服务账号没有这回事，总是 nil
	RegisteredAt *time.Time
	// AddedByID、AddedBy 谁加进名单的（那个账号之后可以被删，名字另存着）；0 与空串 = 不知道（有名单之前就在的）
	AddedByID int64
	AddedBy   string
}

// IsServiceAccount 是否服务账号
func (u *User) IsServiceAccount() bool {
	return u.Kind == UserKindService
}

// IsPerson 是不是人的账号（能登录网页的两种）；种类没写的不算
func (u *User) IsPerson() bool {
	return u.Kind == UserKindLocal || u.Kind == UserKindSocial
}

// CanSignIn 登得进来的人：启用着，而且注册过
func (u *User) CanSignIn() bool {
	return u.IsPerson() && u.Status == UserStatusActive && u.RegisteredAt != nil
}

// EmailUnconfirmed 注册过的本地账号，名单上记着的邮箱还没证明过是他的（有名单之前随手填的，可能填错、可能根本不是邮箱）：
// 不能拿来登录、收验证码，等他自己确认一次。还没注册的不算：邮箱是加进名单时写的，他注册时就会证明
func (u *User) EmailUnconfirmed() bool {
	return u.Kind == UserKindLocal && u.RegisteredAt != nil && u.Email != "" && !u.EmailVerified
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
