// interfaces_user.go 用户与外部身份的仓库与方言接口。

package database

import (
	"context"
	"database/sql"
)

// UserRepository 用户接口。
//
// users 表里人与服务账号共用（kind 区分）：按 id、按用户名读单个账号不分种类；
// 建号、修改、删除、列表、密码登录只作用于人（服务账号另见 ServiceAccountRepository）。
type UserRepository interface {
	// Create 建一个人的账号（种类一律为 human，调用方给的不作数），成功后回填 ID
	Create(ctx context.Context, user *User) error
	// Update 只改人的账号；id 是服务账号时什么也不改
	Update(ctx context.Context, user *User) error
	// Delete 只删人的账号；id 是服务账号时什么也不删
	Delete(ctx context.Context, id int64) error
	// GetByID 任何种类；不存在返回 (nil, nil)
	GetByID(ctx context.Context, id int64) (*User, error)
	// GetByUsername 任何种类（判重名用）；不存在返回 (nil, nil)
	GetByUsername(ctx context.Context, username string) (*User, error)
	// GetByUsernameForPasswordLogin 密码登录专用：外部身份账号与服务账号视为不存在
	GetByUsernameForPasswordLogin(ctx context.Context, username string) (*User, error)
	// ListHumans 人的账号（不含服务账号）
	ListHumans(ctx context.Context) ([]*User, error)
	UpdateLastLogin(ctx context.Context, id int64, ip string) error
}

// UserIdentityRepository 外部身份（OIDC issuer + subject）→ 本地用户
type UserIdentityRepository interface {
	// FindUserID 按身份查本地用户 ID
	FindUserID(ctx context.Context, issuer, subject string) (userID int64, found bool, err error)
	// CreateUserWithIdentity 同一事务内建 users 行与身份行，成功后回填 user.ID。
	// 身份已存在 → ErrIdentityExists；用户名被占 → ErrUsernameTaken；失败整笔回滚。
	CreateUserWithIdentity(ctx context.Context, user *User, issuer, subject string) error
	// ListFederatedUserIDs 拥有外部身份的用户 ID 集合
	ListFederatedUserIDs(ctx context.Context) (map[int64]bool, error)
	// DeleteByUserID 删除用户时一并清掉其身份行（否则同一身份再登录会撞唯一键）
	DeleteByUserID(ctx context.Context, userID int64) error
}

// UserDialect 用户 SQL 方言
type UserDialect interface {
	// Insert 写入人的账号（kind = human）
	Insert(user *User) (query string, args []any)
	Update(user *User) (query string, args []any)
	Delete(id int64) (query string, args []any)
	SelectByID(id int64) (query string, args []any)
	SelectByUsername(username string) (query string, args []any)
	SelectByUsernameForPasswordLogin(username string) (query string, args []any)
	SelectHumans() (query string, args []any)
	UpdateLastLogin(id int64, ip string) (query string, args []any)
	ScanRow(rows *sql.Rows) (*User, error)
}

// UserIdentityDialect 外部身份 SQL 方言
type UserIdentityDialect interface {
	Insert(userID int64, issuer, subject string) (query string, args []any)
	SelectUserID(issuer, subject string) (query string, args []any)
	SelectFederatedUserIDs() (query string, args []any)
	DeleteByUserID(userID int64) (query string, args []any)
	// ClassifyInsertError 把约束冲突映射为 ErrIdentityExists / ErrUsernameTaken，其余原样返回
	ClassifyInsertError(err error) error
}
