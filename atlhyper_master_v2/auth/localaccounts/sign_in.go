package localaccounts

import (
	"context"
	"errors"

	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/atlhyper_master_v2/auth/session"
	"AtlHyper/atlhyper_master_v2/database"
)

// SignIn 账号密码登录。账号不在、口令不对、没有口令是同一个回答（invalid_credentials）、耗时相同；锁住时口令对也不放行（throttled），
// 登录过的设备另算、不受别人连累；停用的账号口令对了才说（account_disabled）
func (a *LocalAccounts) SignIn(ctx context.Context, username, password string, client Client) (*SignedIn, error) {
	ctx, checked := watchPassword(withSource(ctx, client.Address))
	step, err := a.kernel.SignIn.WithPassword(ctx, localaccount.PasswordSignIn{Identifier: username, Password: password, Device: client.Device})
	if err != nil {
		return nil, err
	}
	return a.startSession(ctx, step, checked, client)
}

// AcceptSetupCode 凭设定码设口令，设好就登录进来。口令不合要求（password_rejected）时码还在，换一个再交；
// 码不对、过期、用过了，与账号不在是同一个回答（invalid_code）
func (a *LocalAccounts) AcceptSetupCode(ctx context.Context, username, code, password string, client Client) (*PasswordSet, error) {
	ctx, checked := watchPassword(withSource(ctx, client.Address))
	ctx, old := watchSessions(ctx)
	step, err := a.kernel.Registration.AcceptSetup(ctx, localaccount.SetupAcceptance{Identifier: username, Code: code, Password: password, Device: client.Device})
	if err != nil {
		return nil, err
	}
	// 口令已经设好、码也用掉了：之后的不随请求取消；没登录上不算失败，不然会让人拿同一个码再试一遍
	ctx, cancel := settling(ctx)
	defer cancel()
	out := &PasswordSet{SessionsKept: old.kept, ProgramsKept: step.Done != nil && !a.disconnectPrograms(ctx, accountID(step.Done.UserID))}
	signedIn, err := a.startSession(ctx, step, checked, client)
	if err != nil {
		log.WarnContext(ctx, "口令已经设好，但这台设备没登录上，要用新口令登录", "err", err)
		return out, nil
	}
	out.SignedIn = signedIn
	return out, nil
}

// ChangePassword 本人改口令（要交现在的口令）：别处的登录全部退出，手里这一条换成新的
func (a *LocalAccounts) ChangePassword(ctx context.Context, login Login, current, next string, client Client) (*PasswordSet, error) {
	if current == next {
		return nil, &localaccount.Error{Code: localaccount.CodePasswordRejected,
			Problems: []localaccount.PasswordProblem{{Field: "password", Problem: localaccount.ProblemSameAsCurrent}}}
	}
	ctx, old := watchSessions(withSource(ctx, client.Address))
	changed, err := a.kernel.Password.Change(ctx, localaccount.PasswordChange{
		UserID: kernelID(login.UserID), Current: current, New: next, KeepSession: login.SessionID, Device: client.Device})
	if err != nil {
		return nil, err
	}
	ctx, cancel := settling(ctx)
	defer cancel()
	out := &PasswordSet{EndedSessions: changed.RevokedSessions, SessionsKept: old.kept}
	tokens, err := a.replaceSession(ctx, login, session.SignIn{Method: database.AuthMethodPassword})
	out.ProgramsKept = !a.disconnectPrograms(ctx, login.UserID) // 在换掉手里这一条之后：旧的那条也不能再点允许了
	if err != nil {
		log.WarnContext(ctx, "口令已经换好，但这台设备没换上新的登录，要用新口令登录", "user_id", login.UserID, "err", err)
		return out, nil
	}
	out.SignedIn = &SignedIn{Tokens: tokens, Device: changed.Device}
	return out, nil
}

// ConfirmPassword 本人再交一次口令，确认是他：手里这一条换成新的，记下刚认证过。
// ⛔ 不把这条登录已有的认证时刻交给内核：交了的话，刚登录的人填错口令也会通过
func (a *LocalAccounts) ConfirmPassword(ctx context.Context, login Login, password string, client Client) (*session.Tokens, error) {
	ctx = withSource(ctx, client.Address)
	step, err := a.kernel.StepUp.Begin(ctx, localaccount.StepUpRequest{Current: localaccount.Authentication{UserID: kernelID(login.UserID)}})
	if err != nil {
		return nil, err
	}
	if step, err = a.kernel.StepUp.WithPassword(ctx, localaccount.PasswordStepUp{Flow: step.Flow, Password: password, Device: client.Device}); err != nil {
		return nil, err
	}
	auth, err := finished(ctx, step)
	if err != nil {
		return nil, err
	}
	return a.replaceSession(ctx, login, session.SignIn{Method: database.AuthMethodPassword, At: auth.At})
}

func (a *LocalAccounts) replaceSession(ctx context.Context, login Login, in session.SignIn) (*session.Tokens, error) {
	user, err := a.user(ctx, kernelID(login.UserID))
	if err != nil {
		return nil, err
	}
	tokens, err := a.cfg.Sessions.Replace(ctx, login.SessionID, user, in)
	switch {
	case errors.Is(err, session.ErrSessionEnded):
		return nil, err // 这期间这条登录被别处作废了：网关按「登录已失效」回
	case err != nil:
		return nil, sessionProblem(err)
	}
	return tokens, nil
}

// disconnectPrograms 断开他连着的外部程序；false = 没断干净
func (a *LocalAccounts) disconnectPrograms(ctx context.Context, userID int64) bool {
	if a.cfg.CredentialsReplaced == nil {
		return true
	}
	if err := a.cfg.CredentialsReplaced(ctx, userID); err != nil {
		log.ErrorContext(ctx, "口令已经换了，他连着的外部程序没断干净", "user_id", userID, "err", err)
		return false
	}
	return true
}
