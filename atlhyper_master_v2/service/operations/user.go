// atlhyper_master_v2/service/operations/user.go
// OpsUser 实现 — 成员管理的写入
//
// 密码只归本人，管理员看不到、设不了、改不了。几件能变成别人、或多出一个管理员的事一起守：
//  1. 给注册链接（设定码）、把别人改成管理员、重新启用一个管理员、加一个管理员、改别人的邮箱，动手的人要刚确认过是本人
//  2. 注册链接只在没有配发信时给，只给还没注册的，不能给自己；服务账号不归这里管
//  3. 有人成了管理员，他手里没用掉的设定码作废：发出去时他还不是。停用的也作废
//
// 「至少留一个进得来的管理员」写在改库的语句里（database.UserRepository）。
//
// 加进名单、改邮箱在 user_roster.go；只退出登录、不改账号的在 user_logins.go。
//
// 他连着的外部程序（经 MCP）不随网页登录一起失效，停用、重新启用、删除时在这里断开；没断干净是失败（ProgramsKept），可以再做一次
package operations

import (
	"context"
	"errors"
	"fmt"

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
}

// LocalAccounts 本地账号的口令那一面（auth/localaccounts.LocalAccounts 满足）
type LocalAccounts interface {
	IssueSetupCode(ctx context.Context, actorID, userID int64, revokeNow bool) (*localaccounts.SetupCode, error)
	DiscardSetupCodes(ctx context.Context, userID int64) error
	Unlock(ctx context.Context, actorID int64, target *database.User) error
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
	identity RecentIdentity
	roster   MemberRoster
	mail     MemberMail
}

// NewUserService 创建 UserService
func NewUserService(users database.UserRepository, sessions MemberSessions, accounts LocalAccounts, programs MemberPrograms, identity RecentIdentity, roster MemberRoster, mail MemberMail) *UserService {
	return &UserService{users: users, sessions: sessions, accounts: accounts, programs: programs, identity: identity, roster: roster, mail: mail}
}

// GivesSetupCodes 现在给不给注册链接：没有配发信时才给；配了的，他自己在登录页收验证码，不用经管理员的手
func (s *UserService) GivesSetupCodes(ctx context.Context) (bool, error) {
	configured, err := s.mail.Configured(ctx)
	return !configured && err == nil, err
}

// IssueSetupCode 没有配发信时，给一个还没注册的人一条注册链接（一次性的设定码），由管理员交给他，以前发的作废
func (s *UserService) IssueSetupCode(ctx context.Context, by model.Operator, userID int64) (*localaccounts.SetupCode, error) {
	gives, err := s.GivesSetupCodes(ctx)
	switch {
	case err != nil:
		return nil, err
	case !gives:
		return nil, model.ErrMailConfigured
	}
	if err := s.identity.Require(by); err != nil {
		return nil, err
	}
	before, err := s.mayIssueTo(ctx, by, userID)
	if err != nil {
		return nil, err
	}
	code, err := s.accounts.IssueSetupCode(ctx, by.UserID, userID, false)
	if err != nil {
		return nil, err
	}
	// 判断与发码之间他可能刚注册、刚成了管理员：再看一次，是的话这个码不交出去。
	// 改等级那一边先改等级、再作废码（见 ChangeUserRole），两边不管谁先谁后，都不会留下一个发给普通成员、用起来是管理员的码
	after, err := s.mayIssueTo(ctx, by, userID)
	if err == nil && after.Role == database.UserRoleAdmin && before.Role != database.UserRoleAdmin {
		err = &model.MemberProtected{Reason: model.ProtectedAdmin}
	}
	if err != nil {
		if discardErr := s.accounts.DiscardSetupCodes(context.WithoutCancel(ctx), userID); discardErr != nil {
			memberLog.WarnContext(ctx, "没交出去的设定码没作废成（没有人知道它，一天后过期）", "user_id", userID, "err", discardErr)
		}
		return nil, err
	}
	return code, nil
}

func (s *UserService) mayIssueTo(ctx context.Context, by model.Operator, userID int64) (*database.User, error) {
	target, err := s.member(ctx, userID)
	if err != nil {
		return nil, err
	}
	if refused := localaccounts.RefuseSetupCode(by.UserID, target); refused != "" {
		return nil, &model.MemberProtected{Reason: refused}
	}
	return target, nil
}

// ChangeUserRole 改等级。改成管理员要刚确认过是本人；改完把他没用掉的设定码作废，没作废成算失败（SetupCodesKept），可以再做一次
func (s *UserService) ChangeUserRole(ctx context.Context, by model.Operator, userID int64, role int) error {
	if role == database.UserRoleAdmin {
		if err := s.identity.Require(by); err != nil {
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
			if err := s.identity.Require(by); err != nil {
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
// 名单里没有他了，再来登录进不来。做到一半失败时账号停在停用，再删一次接着做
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
	return s.accounts.Unlock(ctx, by.UserID, target)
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
