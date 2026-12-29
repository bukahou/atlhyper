// interfaces_user.go 人的账号、外部身份与第三方账号的仓库与方言接口。

package database

import (
	"context"
	"database/sql"
	"time"
)

// UserRepository 人的账号（本地与第三方）。
//
// 人的账号就是成员名单上的一行，还没注册的也在里面；加、注册、换邮箱见 MemberRepository。
//
// users 表里三种账号共用（kind 区分）：按 id、按用户名读单个账号不分种类；修改、删除、列表只作用于人
// （服务账号另见 ServiceAccountRepository）。
//
// 改等级、改启停、删除各是一条带条件的语句，「至少留一个进得来的管理员」（同 UsableAdmins）的判断写在条件里：两个管理员同时把对方降级也只成一个。
// 没改成时说明是哪一种：ErrUserNotFound（含 id 是服务账号）、ErrLastActiveAdmin
type UserRepository interface {
	ChangeRole(ctx context.Context, id int64, role int) error
	ChangeStatus(ctx context.Context, id int64, status int) error
	// Delete 删人的账号，连同它的外部身份（同一个事务）。⛔ 本地账号不从这里删：口令与设定码在身份内核的表里，要一起清
	Delete(ctx context.Context, id int64) error
	// GetByID 任何种类；不存在返回 (nil, nil)
	GetByID(ctx context.Context, id int64) (*User, error)
	// GetByUsername 任何种类（判重名用）；不存在返回 (nil, nil)
	GetByUsername(ctx context.Context, username string) (*User, error)
	// ListPeople 名单上的每一个人，还没注册的也在（不含服务账号）
	ListPeople(ctx context.Context) ([]*User, error)
	// UsableAdmins 进得来的管理员的编号，按编号排：启用着，而且设过密码，或用外部账号登录、现在进得来（见 LockedOutExternals）
	UsableAdmins(ctx context.Context) ([]int64, error)
	// HasAdmin 有没有启用着的管理员设过密码、或用外部账号注册过，不管他现在进不进得来
	HasAdmin(ctx context.Context) (bool, error)
	// LockedOutExternals 用外部账号登录的人里，再来登录进不来的，与为什么。停用着的也在，只看外部账号这一面
	LockedOutExternals(ctx context.Context) (map[int64]ExternalLockout, error)
}

// ExternalLockout 用外部账号登录的人为什么进不来
type ExternalLockout string

const (
	LockoutProviderRemoved ExternalLockout = "provider_removed" // 他用的那一家现在没开着
	LockoutEmailChanged    ExternalLockout = "email_changed"    // 那边最近一次给的邮箱和名单上的不一样
)

// OpenUpstreams 现在开着的几家外部登录的签发方（记在每个外部身份上的那一个）。零值 = 没有交代，当成都开着：
// 不管成员的程序（子命令、装配前的核对）用
type OpenUpstreams struct {
	Known   bool
	Issuers []string
}

// UserIdentityRepository 外部身份（签发方 + 编号）→ 用户
type UserIdentityRepository interface {
	// FindUserID 按身份查用户 ID
	FindUserID(ctx context.Context, issuer, subject string) (userID int64, found bool, err error)
}

// SocialUser 第三方账号：外部身份登录要的几样。只给那条路用，与本地账号的读取不是同一个类型
type SocialUser struct {
	ID int64
	// InternalID 由上游身份算出的稳定键：⛔ 不进日志、不出接口；以前建的账号没有（空串）
	InternalID string
	Username   string // 多半没有
	Status     int
	Role       int
	Upstream   string // 上游名（配置里的）
	SocialProfile
}

// SocialProfile 上游给的资料，每次登录按上游这次给的覆盖
type SocialProfile struct {
	DisplayName string
	// Email 照上游给的写法；⛔ 不是名单上的那一个（User.Email），刷新资料不动名单
	Email string
	// EmailVerified 上游说这个邮箱验证过；不是向本系统证明过的
	EmailVerified bool
	AvatarURL     string
}

// SocialIdentity 一个外部身份；(Issuer, Subject) 逐字节比较、唯一
type SocialIdentity struct {
	ID        int64
	UserID    int64
	Issuer    string
	Subject   string
	Email     string
	CreatedAt time.Time
}

// SocialAccountRepository 第三方账号与它的外部身份：每条语句都限定在 kind = social 上，本地账号与服务账号对它不存在
// （只有 UsernameTaken 看全部的行）。这种账号只由名单上还没注册的一行变来（MemberRepository.ClaimExternal）
type SocialAccountRepository interface {
	// FindIdentity 没有返回 (nil, nil)
	FindIdentity(ctx context.Context, issuer, subject string) (*SocialIdentity, error)
	// GetByID 没有这个第三方账号返回 (nil, nil)
	GetByID(ctx context.Context, id int64) (*SocialUser, error)
	// UsernameTaken 三种账号里有没有谁占着这个用户名
	UsernameTaken(ctx context.Context, username string) (bool, error)
	// UpdateProfile 覆盖资料；用户名、等级、启停不动
	UpdateProfile(ctx context.Context, id int64, profile SocialProfile) error
	// RecordSignIn 记下最近一次登录的时间与地址、经哪个上游
	RecordSignIn(ctx context.Context, id int64, upstream, ip string) error
	// HasIssuer 有没有哪个外部身份是这个签发方的（逐字节比较）
	HasIssuer(ctx context.Context, issuer string) (bool, error)
}

// LocalAccountRepository 本地账号：每条语句都限定在 kind = local 上，第三方账号与服务账号对它不存在（只有 UsernameTaken 看全部的行）。
// 口令不在这里（身份内核的 idp_local_passwords）；PasswordHolders 与 SignInCounters 只读它的两张表，给成员页写「设没设密码」「锁着没有」
type LocalAccountRepository interface {
	// GetByID、GetByUsername 没有返回 (nil, nil)
	GetByID(ctx context.Context, id int64) (*User, error)
	GetByUsername(ctx context.Context, username string) (*User, error)
	// GetByVerifiedEmail 只认能拿来登录的邮箱（EmailVerified）；写法见 NormalizeEmail
	GetByVerifiedEmail(ctx context.Context, email string) (*User, error)
	// UsernameTaken 三种账号里有没有谁占着这个用户名
	UsernameTaken(ctx context.Context, username string) (bool, error)
	// Create 建一个本地账号，不经名单、当时就算注册过（启动时建第一个管理员用；别的人都由名单上的一行变来）。
	// 种类一律为 local，调用方给的不作数；成功后回填 ID；还没有口令。撞了 → ErrUsernameTaken / ErrEmailTaken
	Create(ctx context.Context, user *User) error
	// SetUsername、SetEmail 没有这个本地账号 → ErrUserNotFound；撞了 → ErrUsernameTaken / ErrEmailTaken
	SetUsername(ctx context.Context, id int64, username string) error
	SetEmail(ctx context.Context, id int64, email string, verified bool) error
	// UseEmailToSignIn 名单上的邮箱还是 email、账号启用着时，标上能拿它登录；不是了返回 false
	UseEmailToSignIn(ctx context.Context, id int64, email string) (bool, error)
	// AddEmail 还没有邮箱、或有而没证明过是他的，换成这一个，当时就能拿来登录。已经有证明过的、没有这个本地账号 → ErrUserNotFound；名单里已经有人用它 → ErrEmailTaken
	AddEmail(ctx context.Context, id int64, email string) error
	// SetDisplayName 没有这个本地账号 → ErrUserNotFound；和别的账号的账号名、名字一样（A–Z 不分大小写）→ ErrNameTaken
	SetDisplayName(ctx context.Context, id int64, name string) error
	// Disable 停用；没有这个本地账号时什么都不做
	Disable(ctx context.Context, id int64) error
	// Delete 只删账号这一行（口令、设定码由身份内核先清掉）；没有时什么都不做
	Delete(ctx context.Context, id int64) error
	// RecordSignIn 记下最近一次登录的时间与地址
	RecordSignIn(ctx context.Context, id int64, ip string) error
	// PasswordHolders 设过口令的有哪些
	PasswordHolders(ctx context.Context) (map[int64]bool, error)
	// SignInCounters 这几个键在账号那一维的登录失败计数（没有的不返回）
	SignInCounters(ctx context.Context, keys []string) (map[string]SignInCounter, error)
}

// SignInCounter 身份内核记着的一个登录失败计数（原始值，锁没锁由内核的规则判）
type SignInCounter struct {
	Fails     int
	FirstFail time.Time
	DecayFrom time.Time
}

// UserDialect 用户 SQL 方言
type UserDialect interface {
	// ChangeRole、ChangeStatus 改了之后就没有进得来的管理员时一行都不改
	ChangeRole(id int64, role int, open OpenUpstreams) (query string, args []any)
	ChangeStatus(id int64, status int, open OpenUpstreams) (query string, args []any)
	Delete(id int64) (query string, args []any)
	// DeleteIdentities 删这个人的外部身份；id 不是人的账号时什么也不删
	DeleteIdentities(id int64) (query string, args []any)
	SelectByID(id int64) (query string, args []any)
	SelectByUsername(username string) (query string, args []any)
	SelectPeople() (query string, args []any)
	SelectUsableAdmins(open OpenUpstreams) (query string, args []any)
	// CountAdmins 启用着、设过密码或用外部账号注册过的管理员
	CountAdmins() (query string, args []any)
	// SelectLockedOutExternals 返回编号与 ExternalLockout
	SelectLockedOutExternals(open OpenUpstreams) (query string, args []any)
	ScanRow(rows *sql.Rows) (*User, error)
}

// LocalAccountDialect 本地账号 SQL 方言
type LocalAccountDialect interface {
	SelectByID(id int64) (query string, args []any)
	SelectByUsername(username string) (query string, args []any)
	SelectByVerifiedEmail(email string) (query string, args []any)
	ScanUser(row interface{ Scan(...any) error }) (*User, error)
	Insert(user *User, now time.Time) (query string, args []any)
	SetUsername(id int64, username string, now time.Time) (query string, args []any)
	SetEmail(id int64, email string, verified bool, now time.Time) (query string, args []any)
	UseEmailToSignIn(id int64, email string, now time.Time) (query string, args []any)
	AddEmail(id int64, email string, now time.Time) (query string, args []any)
	SetDisplayName(id int64, name string, now time.Time) (query string, args []any)
	Disable(id int64, now time.Time) (query string, args []any)
	Delete(id int64) (query string, args []any)
	RecordSignIn(id int64, ip string, now time.Time) (query string, args []any)
	// CountByUsername 三种账号都算
	CountByUsername(username string) (query string, args []any)
	SelectPasswordHolders() (query string, args []any)
	SelectSignInCounters(keys []string) (query string, args []any)
	// IsDuplicate 写入失败是否因为撞了唯一约束
	IsDuplicate(err error) bool
}

// UserIdentityDialect 外部身份 SQL 方言
type UserIdentityDialect interface {
	SelectUserID(issuer, subject string) (query string, args []any)
}

// SocialAccountDialect 第三方账号 SQL 方言
type SocialAccountDialect interface {
	SelectIdentity(issuer, subject string) (query string, args []any)
	ScanIdentity(row interface{ Scan(...any) error }) (*SocialIdentity, error)
	SelectByID(id int64) (query string, args []any)
	ScanUser(row interface{ Scan(...any) error }) (*SocialUser, error)
	InsertIdentity(identity *SocialIdentity) (query string, args []any)
	UpdateProfile(id int64, profile SocialProfile, now time.Time) (query string, args []any)
	RecordSignIn(id int64, upstream, ip string, now time.Time) (query string, args []any)
	// CountByUsername、CountByIssuer 各有几行（三种账号都算）
	CountByUsername(username string) (query string, args []any)
	CountByIssuer(issuer string) (query string, args []any)
}
