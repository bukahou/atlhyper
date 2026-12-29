// atlhyper_master_v2/service/query/user.go
// QueryUser 实现 — 用户读取
//
// admin 下用户接口（user*.go）的读取都经这里，Gateway 不直接访问数据库。
package query

import (
	"context"

	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/common/logger"
)

var userLog = logger.Module("Users")

// UserQuery 用户与外部身份查询（满足 service.QueryUser）
type UserQuery struct {
	userRepo     database.UserRepository
	identityRepo database.UserIdentityRepository
	// localAccounts 本地账号的口令那一面（auth/localaccounts.LocalAccounts 满足）
	localAccounts LocalAccountReader
}

// NewUserQuery 创建 UserQuery
func NewUserQuery(userRepo database.UserRepository, identityRepo database.UserIdentityRepository, localAccounts LocalAccountReader) *UserQuery {
	return &UserQuery{userRepo: userRepo, identityRepo: identityRepo, localAccounts: localAccounts}
}

// LocalAccountReader 本地账号的口令那一面里，读得到的
type LocalAccountReader interface {
	States(ctx context.Context, users []*database.User) (map[int64]localaccounts.AccountState, error)
}

func (q *UserQuery) GetUserByID(ctx context.Context, id int64) (*database.User, error) {
	return q.userRepo.GetByID(ctx, id)
}

// NameForPages 见 service.QueryUser。查不到、读库失败的照记的写：编号也认得出是同一个人
func (q *UserQuery) NameForPages(ctx context.Context, recorded string) string {
	id, numbered := database.NumberedLabel(recorded)
	if !numbered {
		return recorded
	}
	u, err := q.userRepo.GetByID(ctx, id)
	if err != nil {
		userLog.Warn("读账号失败，页面上照库里记的编号写", "user_id", id, "err", err)
	}
	if err != nil || u == nil {
		return recorded
	}
	return u.FriendlyLabelInside()
}

// ListUsers 人的账号（用户管理只管人；服务账号另见 ListServiceAccounts）
func (q *UserQuery) ListUsers(ctx context.Context) ([]*database.User, error) {
	return q.userRepo.ListPeople(ctx)
}

// UsableAdmins 进得来的管理员的编号
func (q *UserQuery) UsableAdmins(ctx context.Context) ([]int64, error) {
	return q.userRepo.UsableAdmins(ctx)
}

// LockedOutExternals 用外部账号登录的人里，再来登录进不来的，与为什么
func (q *UserQuery) LockedOutExternals(ctx context.Context) (map[int64]database.ExternalLockout, error) {
	return q.userRepo.LockedOutExternals(ctx)
}

// LocalAccountStates 成员页要的：本地账号设没设过密码、锁到什么时候
func (q *UserQuery) LocalAccountStates(ctx context.Context, users []*database.User) (map[int64]localaccounts.AccountState, error) {
	return q.localAccounts.States(ctx, users)
}

// FindUserIDByIdentity 按外部身份（issuer + subject）查本地用户 ID
func (q *UserQuery) FindUserIDByIdentity(ctx context.Context, issuer, subject string) (int64, bool, error) {
	return q.identityRepo.FindUserID(ctx, issuer, subject)
}
