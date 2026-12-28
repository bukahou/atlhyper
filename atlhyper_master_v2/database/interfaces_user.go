// interfaces_user.go 人的账号、外部身份与第三方账号的仓库与方言接口。

package database

import (
	"context"
	"database/sql"
	"time"
)

// UserRepository 人的账号（本地与第三方）。
//
// 「成员」是批准过的人（启用或停用着）；还在等批准的、没通过的另见 ApplicantRepository，列表里没有他们，改等级、启停、删除都改不到。
//
// users 表里三种账号共用（kind 区分）：按 id、按用户名读单个账号不分种类；修改、删除、列表只作用于人
// （服务账号另见 ServiceAccountRepository）；本地账号由 LocalAccountRepository 建，第三方账号由 SocialAccountRepository 建。
//
// 改等级、改启停、删除各是一条带条件的语句，「至少留一个进得来的管理员」（同 UsableAdmins）的判断写在条件里：两个管理员同时把对方降级也只成一个。
// 没改成时说明是哪一种：ErrUserNotFound（含 id 是服务账号）、ErrNotAMember、ErrLastActiveAdmin
type UserRepository interface {
	ChangeRole(ctx context.Context, id int64, role int) error
	ChangeStatus(ctx context.Context, id int64, status int) error
	// Delete 删人的账号，连同它的外部身份（同一个事务）。⛔ 本地账号不从这里删：口令与设定码在身份内核的表里，要一起清
	Delete(ctx context.Context, id int64) error
	// GetByID 任何种类；不存在返回 (nil, nil)
	GetByID(ctx context.Context, id int64) (*User, error)
	// GetByUsername 任何种类（判重名用）；不存在返回 (nil, nil)
	GetByUsername(ctx context.Context, username string) (*User, error)
	// ListPeople 成员（不含服务账号，也不含还没批准的人）
	ListPeople(ctx context.Context) ([]*User, error)
	// UsableAdmins 进得来的管理员的编号，按编号排：启用着，而且设过密码或用外部账号登录
	UsableAdmins(ctx context.Context) ([]int64, error)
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
	Email       string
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
// （只有 UsernameTaken 看全部的行）
type SocialAccountRepository interface {
	// FindIdentity 没有返回 (nil, nil)
	FindIdentity(ctx context.Context, issuer, subject string) (*SocialIdentity, error)
	// GetByID 没有这个第三方账号返回 (nil, nil)
	GetByID(ctx context.Context, id int64) (*SocialUser, error)
	// UsernameTaken 三种账号里有没有谁占着这个用户名
	UsernameTaken(ctx context.Context, username string) (bool, error)
	// CreateWithIdentity 同一事务内建账号与它的外部身份，成功后回填两边的编号；失败时两行都不留。
	// 稳定键已被占 → ErrInternalIDTaken；身份已存在 → ErrIdentityExists；用户名被占 → ErrUsernameTaken
	CreateWithIdentity(ctx context.Context, user *SocialUser, identity *SocialIdentity) error
	// CreateApplicant 同上，第一次来的人：状态与等级不由调用方定，和账号写在同一条插入里 ——
	// 上游说验证过的邮箱在预先批准的名单里，就是启用、名单上的等级，名单里的那一条随之用掉并返回；
	// 不在就是等批准（0 级），等的人已经满了 → ErrTooManyWaiting、什么都不留
	CreateApplicant(ctx context.Context, user *SocialUser, identity *SocialIdentity) (*PreapprovedEmail, error)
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
	// GetByVerifiedEmail 只认向本系统证明过的邮箱
	GetByVerifiedEmail(ctx context.Context, email string) (*User, error)
	// UsernameTaken 三种账号里有没有谁占着这个用户名
	UsernameTaken(ctx context.Context, username string) (bool, error)
	// Create 建一个本地账号（种类一律为 local，调用方给的不作数），成功后回填 ID；还没有口令。撞了 → ErrUsernameTaken / ErrEmailTaken
	Create(ctx context.Context, user *User) error
	// SetUsername、SetEmail 没有这个本地账号 → ErrUserNotFound；撞了 → ErrUsernameTaken / ErrEmailTaken
	SetUsername(ctx context.Context, id int64, username string) error
	SetEmail(ctx context.Context, id int64, email string, verified bool) error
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
	ChangeRole(id int64, role int) (query string, args []any)
	ChangeStatus(id int64, status int) (query string, args []any)
	Delete(id int64) (query string, args []any)
	// DeleteIdentities 删这个人的外部身份；id 不是人的账号时什么也不删
	DeleteIdentities(id int64) (query string, args []any)
	SelectByID(id int64) (query string, args []any)
	SelectByUsername(username string) (query string, args []any)
	SelectPeople() (query string, args []any)
	SelectUsableAdmins() (query string, args []any)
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
	InsertUser(user *SocialUser, now time.Time) (query string, args []any)
	// InsertWaiting 状态一律写成等批准；等的人已经有 max 个时一行都不写
	InsertWaiting(user *SocialUser, max int, now time.Time) (query string, args []any)
	InsertIdentity(identity *SocialIdentity) (query string, args []any)
	UpdateProfile(id int64, profile SocialProfile, now time.Time) (query string, args []any)
	RecordSignIn(id int64, upstream, ip string, now time.Time) (query string, args []any)
	// CountByInternalID、CountByUsername、CountByIssuer 各有几行（三种账号都算）
	CountByInternalID(internalID string) (query string, args []any)
	CountByUsername(username string) (query string, args []any)
	CountByIssuer(issuer string) (query string, args []any)
	// IsDuplicate 写入失败是否因为撞了唯一约束
	IsDuplicate(err error) bool
}
