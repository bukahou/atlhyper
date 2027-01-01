package operations

import (
	"context"
	"errors"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 退出登录，不改账号：本人退出别处的，管理员退出一个成员的全部（用外部账号登录的没有密码可以收回，怀疑被盗时用它）。
//
// 先作废网页登录、再断开外部程序：反过来的话，还没作废的那条登录可以在两步之间再点一次允许。做到一半不随请求取消

// EndOtherLogins 本人退出别处的登录，留着手里这一条（keepSessionID），连着的外部程序一起断开
func (s *UserService) EndOtherLogins(ctx context.Context, userID int64, keepSessionID string) (*model.EndedLogins, error) {
	ctx = context.WithoutCancel(ctx)
	n, err := s.sessions.RevokeOthers(ctx, userID, keepSessionID, database.SessionRevokeByOwner)
	return s.endPrograms(ctx, userID, n, err)
}

// EndMemberLogins 管理员退出一个成员的全部登录，两种账号都行；他还能再登录进来，要拦住得停用。不能对自己（自己的用 EndOtherLogins）
func (s *UserService) EndMemberLogins(ctx context.Context, by model.Operator, userID int64) (*model.EndedLogins, error) {
	if userID == by.UserID {
		return nil, &model.MemberProtected{Reason: model.ProtectedSelf}
	}
	if _, err := s.member(ctx, userID); err != nil {
		return nil, err
	}
	ctx = context.WithoutCancel(ctx)
	n, err := s.sessions.RevokeUser(ctx, userID, database.SessionRevokeByAdmin)
	return s.endPrograms(ctx, userID, n, err)
}

// SignOutEverywhere 系统退出一个人的全部登录、断开连着的程序（上游的邮箱和名单对不上时，见 auth/externallogin）。
// 两样都去做，没做成的一起报出来（*model.SessionsKept、*model.ProgramsKept）；不随请求取消
func (s *UserService) SignOutEverywhere(ctx context.Context, userID int64) error {
	ctx = context.WithoutCancel(ctx)
	var failed []error
	if _, err := s.sessions.RevokeUser(ctx, userID, database.SessionRevokeEmailChanged); err != nil {
		failed = append(failed, &model.SessionsKept{Err: err})
	}
	if err := s.programs.DisconnectAll(ctx, userID); err != nil {
		failed = append(failed, &model.ProgramsKept{Err: err})
	}
	return errors.Join(failed...)
}

// endPrograms 网页登录作废了 n 条（或没作废成）之后：断开他的外部程序
func (s *UserService) endPrograms(ctx context.Context, userID, n int64, revokeErr error) (*model.EndedLogins, error) {
	if revokeErr != nil {
		return nil, &model.SessionsKept{Err: revokeErr}
	}
	out := &model.EndedLogins{Sessions: int(n)}
	if err := s.programs.DisconnectAll(ctx, userID); err != nil {
		memberLog.ErrorContext(ctx, "登录都退出了，连着的外部程序没断干净", "user_id", userID, "err", err)
		out.ProgramsKept = true
	}
	return out, nil
}
