// interfaces_user.go 人的账号、外部身份与第三方账号的仓库与方言接口。

package database

import (
	"context"
	"database/sql"
	"time"
)

// UserRepository 人的账号（本地与第三方）。
//
// users 表里三种账号共用（kind 区分）：按 id、按用户名读单个账号不分种类；修改、删除、列表只作用于人
// （服务账号另见 ServiceAccountRepository）；建号与密码登录只作用于本地账号（第三方账号由 SocialAccountRepository 建）。
type UserRepository interface {
	// Create 建一个本地账号（种类一律为 local，调用方给的不作数），成功后回填 ID
	Create(ctx context.Context, user *User) error
	// Update 改人的账号；id 是服务账号时什么也不改
	Update(ctx context.Context, user *User) error
	// Delete 删人的账号，连同它的外部身份（同一个事务）；id 是服务账号时什么也不删
	Delete(ctx context.Context, id int64) error
	// GetByID 任何种类；不存在返回 (nil, nil)
	GetByID(ctx context.Context, id int64) (*User, error)
	// GetByUsername 任何种类（判重名用）；不存在返回 (nil, nil)
	GetByUsername(ctx context.Context, username string) (*User, error)
	// GetByUsernameForPasswordLogin 密码登录专用：只看得见本地账号
	GetByUsernameForPasswordLogin(ctx context.Context, username string) (*User, error)
	// ListPeople 人的账号（不含服务账号）
	ListPeople(ctx context.Context) ([]*User, error)
	UpdateLastLogin(ctx context.Context, id int64, ip string) error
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
	// CreateWithIdentity 同一事务内建账号（0 级）与它的外部身份，成功后回填两边的编号；失败时两行都不留。
	// 稳定键已被占 → ErrInternalIDTaken；身份已存在 → ErrIdentityExists；用户名被占 → ErrUsernameTaken
	CreateWithIdentity(ctx context.Context, user *SocialUser, identity *SocialIdentity) error
	// UpdateProfile 覆盖资料；用户名、等级、启停不动
	UpdateProfile(ctx context.Context, id int64, profile SocialProfile) error
	// RecordSignIn 记下最近一次登录的时间与地址、经哪个上游
	RecordSignIn(ctx context.Context, id int64, upstream, ip string) error
	// HasIssuer 有没有哪个外部身份是这个签发方的（逐字节比较）
	HasIssuer(ctx context.Context, issuer string) (bool, error)
}

// UserDialect 用户 SQL 方言
type UserDialect interface {
	// Insert 写入本地账号（kind = local）
	Insert(user *User) (query string, args []any)
	Update(user *User) (query string, args []any)
	Delete(id int64) (query string, args []any)
	// DeleteIdentities 删这个人的外部身份；id 不是人的账号时什么也不删
	DeleteIdentities(id int64) (query string, args []any)
	SelectByID(id int64) (query string, args []any)
	SelectByUsername(username string) (query string, args []any)
	SelectByUsernameForPasswordLogin(username string) (query string, args []any)
	SelectPeople() (query string, args []any)
	UpdateLastLogin(id int64, ip string) (query string, args []any)
	ScanRow(rows *sql.Rows) (*User, error)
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
