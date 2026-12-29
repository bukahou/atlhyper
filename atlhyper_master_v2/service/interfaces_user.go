package service

import (
	"context"

	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// QueryUser 用户读取能力。
//
// 登录、改密码在 auth/localaccounts，这里只读。
type QueryUser interface {
	GetUserByID(ctx context.Context, id int64) (*database.User, error)
	// NameForPages 库里记的「谁」在页面上怎么写：记成编号的（没有名字的人）换成邮箱，别的原样（database.NumberedLabel）
	NameForPages(ctx context.Context, recorded string) string
	// ListUsers 成员名单上的每一个人，还没注册的也在（不含服务账号）
	ListUsers(ctx context.Context) ([]*database.User, error)
	// UsableAdmins 进得来的管理员的编号（见 database.UserRepository）
	UsableAdmins(ctx context.Context) ([]int64, error)
	// LockedOutExternals 用外部账号登录的人里，再来登录进不来的，与为什么
	LockedOutExternals(ctx context.Context) (map[int64]database.ExternalLockout, error)
	// LocalAccountStates 这几个人里的本地账号：设没设过密码、锁到什么时候（别的种类不在结果里）
	LocalAccountStates(ctx context.Context, users []*database.User) (map[int64]localaccounts.AccountState, error)
	// FindUserIDByIdentity 按外部身份（issuer + subject）查本地用户 ID
	FindUserIDByIdentity(ctx context.Context, issuer, subject string) (int64, bool, error)
}

// OpsUser 成员管理的写入能力。by 是动手的人；能不能做由实现判（operations/user.go），没让做时的错误：
// *model.ReauthRequired、*model.MemberProtected、*model.InputProblem、*model.SessionsKept、*model.ProgramsKept、database.ErrUserNotFound、
// database.ErrEmailTaken、database.ErrLastActiveAdmin，与身份内核带码的错误
type OpsUser interface {
	AddMembers(ctx context.Context, by model.Operator, emails []string, role int) ([]model.MemberAdded, error)
	ChangeMemberEmail(ctx context.Context, by model.Operator, userID int64, email string) error
	IssueSetupCode(ctx context.Context, by model.Operator, userID int64) (*localaccounts.SetupCode, error)
	ChangeUserRole(ctx context.Context, by model.Operator, userID int64, role int) error
	ChangeUserStatus(ctx context.Context, by model.Operator, userID int64, status int) error
	UnlockUser(ctx context.Context, by model.Operator, userID int64) error
	DeleteUser(ctx context.Context, by model.Operator, userID int64) error
	EndMemberLogins(ctx context.Context, by model.Operator, userID int64) (*model.EndedLogins, error)
	EndOtherLogins(ctx context.Context, userID int64, keepSessionID string) (*model.EndedLogins, error)
}
