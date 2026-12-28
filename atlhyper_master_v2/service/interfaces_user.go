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
	// ListUsers 成员（不含服务账号，也不含还没批准的人，见 QueryApplicants）
	ListUsers(ctx context.Context) ([]*database.User, error)
	// UsableAdmins 进得来的管理员的编号：启用着，而且设过密码或用外部账号登录
	UsableAdmins(ctx context.Context) ([]int64, error)
	// LocalAccountStates 这几个人里的本地账号：设没设过密码、锁到什么时候（别的种类不在结果里）
	LocalAccountStates(ctx context.Context, users []*database.User) (map[int64]localaccounts.AccountState, error)
	// FindUserIDByIdentity 按外部身份（issuer + subject）查本地用户 ID
	FindUserIDByIdentity(ctx context.Context, issuer, subject string) (int64, bool, error)
}

// QueryApplicants 谁在等批准、预先批准了哪些邮箱
type QueryApplicants interface {
	GetAdmissions(ctx context.Context) (*model.Admissions, error)
}

// OpsApplicants 批准、拒绝第一次用外部账号登录的人，与预先批准的名单。没让做时的错误：*model.ReauthRequired、*model.InputProblem、
// *model.PreapprovalRefused、database.ErrApplicantChanged、database.ErrEmailNotPreapproved
type OpsApplicants interface {
	ApproveApplicant(ctx context.Context, by model.Operator, userID int64, seen model.ApplicantState, role int) error
	RejectApplicant(ctx context.Context, userID int64) error
	DeleteApplicant(ctx context.Context, userID int64) error
	PreapproveEmail(ctx context.Context, by model.Operator, email string, role int) (*model.PreapprovalAdded, error)
	RemovePreapproval(ctx context.Context, email string) error
}

// OpsUser 成员管理的写入能力。by 是动手的人；能不能做由实现判（operations/user.go），没让做时的错误：
// *model.ReauthRequired、*model.MemberProtected、*model.SessionsKept、database.ErrUserNotFound、database.ErrNotAMember、database.ErrLastActiveAdmin，与身份内核带码的错误
type OpsUser interface {
	CreateMember(ctx context.Context, by model.Operator, n localaccounts.NewAccount) (id int64, code *localaccounts.SetupCode, err error)
	IssueSetupCode(ctx context.Context, by model.Operator, userID int64, revokeNow bool) (*localaccounts.SetupCode, error)
	ChangeUserRole(ctx context.Context, by model.Operator, userID int64, role int) error
	ChangeUserStatus(ctx context.Context, by model.Operator, userID int64, status int) error
	UnlockUser(ctx context.Context, by model.Operator, userID int64) error
	DeleteUser(ctx context.Context, by model.Operator, userID int64) error
	EndMemberLogins(ctx context.Context, by model.Operator, userID int64) (*model.EndedLogins, error)
	EndOtherLogins(ctx context.Context, userID int64, keepSessionID string) (*model.EndedLogins, error)
}
