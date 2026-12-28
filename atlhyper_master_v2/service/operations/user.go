// atlhyper_master_v2/service/operations/user.go
// OpsUser 实现 — 成员管理的写入
//
// 能给一个人发设定码，就等于能变成那个人。所以这几件一起守，都在这个文件里：
//  1. 建号（会交回设定码）、发设定码、把别人改成管理员、重新启用一个管理员，动手的人要刚确认过是本人
//  2. 不能发给自己、别的管理员、用外部账号登录的（没有密码）；服务账号不归这里管
//  3. 有人成了管理员，他手里没用掉的设定码作废：发出去时他还不是。停用的也作废
//
// 「至少留一个启用中的管理员」写在改库的语句里（database.UserRepository）。
//
// 只退出登录、不改账号的在 user_logins.go。
//
// 他连着的外部程序（经 MCP）不随网页登录一起失效，停用、重新启用、删除时在这里断开；没断干净是失败（ProgramsKept），可以再做一次
package operations

import (
	"context"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/logger"
)

// MemberSessions 网页登录那一面（auth/session.Manager 满足）
type MemberSessions interface {
	// RevokeUser 作废一个用户的全部网页登录；RevokeOthers 留下 keepID 这一条
	RevokeUser(ctx context.Context, userID int64, reason string) (int64, error)
	RevokeOthers(ctx context.Context, userID int64, keepID, reason string) (int64, error)
	// ConfirmedRecently 认证时刻是 at 的登录，算不算刚确认过是本人
	ConfirmedRecently(at time.Time) bool
}

// LocalAccounts 本地账号的口令那一面（auth/localaccounts.LocalAccounts 满足）
type LocalAccounts interface {
	Create(ctx context.Context, actorID int64, n localaccounts.NewAccount) (int64, error)
	IssueSetupCode(ctx context.Context, actorID, userID int64, revokeNow bool) (*localaccounts.SetupCode, error)
	DiscardSetupCodes(ctx context.Context, userID int64) error
	Unlock(ctx context.Context, actorID int64, username string) error
	Delete(ctx context.Context, actorID, userID int64, disable func(ctx context.Context) error) error
}

// MemberPrograms 成员连着的外部程序（auth/programaccess.ProgramAccess 满足）
type MemberPrograms interface {
	// DisconnectAll 断开他的全部程序，可以重复调；返回错误 = 可能没断干净
	DisconnectAll(ctx context.Context, userID int64) error
	// EraseUser 连同允许的记录一起清掉；账号要先停用
	EraseUser(ctx context.Context, userID int64) error
}

var memberLog = logger.Module("Members")

// UserService 成员管理的写入操作
type UserService struct {
	users    database.UserRepository
	sessions MemberSessions
	accounts LocalAccounts
	programs MemberPrograms
}

// NewUserService 创建 UserService
func NewUserService(users database.UserRepository, sessions MemberSessions, accounts LocalAccounts, programs MemberPrograms) *UserService {
	return &UserService{users: users, sessions: sessions, accounts: accounts, programs: programs}
}

// CreateMember 建一个本地账号并发给他设口令的码（管理员不知道、也定不了他的口令）。
// 账号建好了而码没发出来时，码为 nil、错误也为 nil：再给他发一次就行
func (s *UserService) CreateMember(ctx context.Context, by model.Operator, n localaccounts.NewAccount) (id int64, code *localaccounts.SetupCode, err error) {
	if err := s.requireRecent(by); err != nil {
		return 0, nil, err
	}
	if id, err = s.accounts.Create(ctx, by.UserID, n); err != nil {
		return 0, nil, err
	}
	code, err = s.accounts.IssueSetupCode(ctx, by.UserID, id, false)
	if err != nil {
		memberLog.ErrorContext(ctx, "账号建好了，设定码没发出来", "user_id", id, "err", err)
		return id, nil, nil
	}
	return id, code, nil
}

// IssueSetupCode 给一个本地账号发设口令的码，以前发的作废。revokeNow = 怀疑被盗：旧口令当场作废、他的登录全部退出
func (s *UserService) IssueSetupCode(ctx context.Context, by model.Operator, userID int64, revokeNow bool) (*localaccounts.SetupCode, error) {
	if err := s.requireRecent(by); err != nil {
		return nil, err
	}
	if err := s.mayIssueTo(ctx, by, userID); err != nil {
		return nil, err
	}
	code, err := s.accounts.IssueSetupCode(ctx, by.UserID, userID, revokeNow)
	if err != nil {
		return nil, err
	}
	// 判断与发码之间他可能刚成了管理员：再看一次，是的话这个码不交出去。
	// 改等级那一边先改等级、再作废码（见 ChangeUserRole），两边不管谁先谁后，管理员手里都不会留下能用的码
	if err := s.mayIssueTo(ctx, by, userID); err != nil {
		if discardErr := s.accounts.DiscardSetupCodes(context.WithoutCancel(ctx), userID); discardErr != nil {
			memberLog.WarnContext(ctx, "没交出去的设定码没作废成（没有人知道它，一天后过期）", "user_id", userID, "err", discardErr)
		}
		return nil, err
	}
	return code, nil
}

func (s *UserService) mayIssueTo(ctx context.Context, by model.Operator, userID int64) error {
	target, err := s.member(ctx, userID)
	if err != nil {
		return err
	}
	if refused := localaccounts.RefuseSetupCode(by.UserID, target); refused != "" {
		return &model.MemberProtected{Reason: refused}
	}
	return nil
}

// ChangeUserRole 改等级。改成管理员要刚确认过是本人；改完把他没用掉的设定码作废，没作废成算失败（SetupCodesKept），可以再做一次
func (s *UserService) ChangeUserRole(ctx context.Context, by model.Operator, userID int64, role int) error {
	if role == database.UserRoleAdmin {
		if err := s.requireRecent(by); err != nil {
			return err
		}
	}
	if err := s.users.ChangeRole(ctx, userID, role); err != nil || role != database.UserRoleAdmin {
		return err
	}
	if err := s.accounts.DiscardSetupCodes(context.WithoutCancel(ctx), userID); err != nil {
		return &model.SetupCodesKept{Err: err}
	}
	return nil
}

// ChangeUserStatus 启用或停用；停用时把他手里的东西都收回，重新启用也不复活
func (s *UserService) ChangeUserStatus(ctx context.Context, by model.Operator, userID int64, status int) error {
	if status == database.UserStatusActive {
		return s.enable(ctx, by, userID)
	}
	if userID == by.UserID {
		return &model.MemberProtected{Reason: model.ProtectedSelf}
	}
	if err := s.users.ChangeStatus(ctx, userID, status); err != nil {
		return err
	}
	return s.shutOut(ctx, userID)
}

// enable 停用着的，启用之前再收回一次：停用那一次可能没做干净，停用的同时也可能刚好有一次登录写了进来，启用了它们就又能用了。
// 启用一个管理员等于多出一个管理员，同给管理员等级一样要刚确认过是本人
func (s *UserService) enable(ctx context.Context, by model.Operator, userID int64) error {
	target, err := s.member(ctx, userID)
	if err != nil {
		return err
	}
	if target.Status != database.UserStatusActive {
		if target.Role == database.UserRoleAdmin {
			if err := s.requireRecent(by); err != nil {
				return err
			}
		}
		if err := s.shutOut(ctx, userID); err != nil {
			return err
		}
	}
	return s.users.ChangeStatus(ctx, userID, database.UserStatusActive)
}

// shutOut 收回一个停用着的人手里的东西：网页登录、没用掉的设定码、连着的外部程序。停用着的时候它们都用不了，不收回的话，
// 重新启用就又能用了。每一样都去做，没做成的一起报出来；不随请求取消
func (s *UserService) shutOut(ctx context.Context, userID int64) error {
	ctx = context.WithoutCancel(ctx)
	var failed []error
	if _, err := s.sessions.RevokeUser(ctx, userID, database.SessionRevokeUserDisabled); err != nil {
		failed = append(failed, &model.SessionsKept{Err: err})
	}
	if err := s.accounts.DiscardSetupCodes(ctx, userID); err != nil {
		failed = append(failed, &model.SetupCodesKept{Err: err})
	}
	if err := s.programs.DisconnectAll(ctx, userID); err != nil {
		failed = append(failed, &model.ProgramsKept{Err: err})
	}
	return errors.Join(failed...)
}

// DeleteUser 删除用户，连同它的全部登录与连着的外部程序。本地账号的口令与设定码一起清；第三方账号的外部身份一起删，
// 同一个外部身份之后再登录是一个新的 0 级账号。做到一半失败时账号停在停用，再删一次接着做
func (s *UserService) DeleteUser(ctx context.Context, by model.Operator, userID int64) error {
	if userID == by.UserID {
		return &model.MemberProtected{Reason: model.ProtectedSelf}
	}
	target, err := s.member(ctx, userID)
	if err != nil {
		return err
	}
	retire := func(ctx context.Context) error { return s.retire(ctx, userID) }
	if target.Kind == database.UserKindLocal {
		return s.accounts.Delete(ctx, by.UserID, userID, retire)
	}
	if err := retire(ctx); err != nil {
		return err
	}
	return s.users.Delete(ctx, userID)
}

// retire 删之前：先停用（带着「至少留一个管理员」的条件），再清掉他连着的程序 —— 反过来的话，清的同时程序又能连上来
func (s *UserService) retire(ctx context.Context, userID int64) error {
	if err := s.users.ChangeStatus(ctx, userID, database.UserStatusDisabled); err != nil {
		return err
	}
	if err := s.programs.EraseUser(ctx, userID); err != nil {
		return &model.ProgramsKept{Err: err}
	}
	return nil
}

// UnlockUser 解开一个本地账号连续输错的锁定
func (s *UserService) UnlockUser(ctx context.Context, by model.Operator, userID int64) error {
	target, err := s.member(ctx, userID)
	if err != nil {
		return err
	}
	if target.Kind != database.UserKindLocal {
		return &model.MemberProtected{Reason: model.ProtectedSocial}
	}
	return s.accounts.Unlock(ctx, by.UserID, target.Username)
}

// member 成员管理只管人：不存在、或该 id 是服务账号都是 ErrUserNotFound
func (s *UserService) member(ctx context.Context, id int64) (*database.User, error) {
	u, err := s.users.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("读账号: %w", err)
	}
	if u == nil || !u.IsPerson() {
		return nil, database.ErrUserNotFound
	}
	return u, nil
}

// requireRecent 动手的人刚确认过是本人才放行。不知道什么时候认证的（升级前的登录、不是网页登录进来的）一律过不了
func (s *UserService) requireRecent(by model.Operator) error {
	if by.UserID != 0 && s.sessions.ConfirmedRecently(by.AuthenticatedAt) {
		return nil
	}
	if by.Kind == database.UserKindSocial {
		return &model.ReauthRequired{Method: model.ReauthExternal, Provider: by.Upstream}
	}
	return &model.ReauthRequired{Method: model.ReauthPassword}
}
