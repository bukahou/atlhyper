package localaccounts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bukahou/akasha/pkg/idp/account"
	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/session"
)

// kernelRevoker 内核要踢会话时踢的是我们自己的会话表。踢失败时内核只发一条事件、照样说口令换好了，
// 所以另记进这次请求的 keptSessions，由发起的那一处照实交出去
type kernelRevoker struct{ sessions Sessions }

// keptSessions 这次换口令时，以前的登录没退出成
type keptSessions struct{ kept bool }

type keptSessionsKey struct{}

// watchSessions 在返回的 ctx 上换口令，以前的登录退没退出成记在 watched 里
func watchSessions(ctx context.Context) (context.Context, *keptSessions) {
	watched := &keptSessions{}
	return context.WithValue(ctx, keptSessionsKey{}, watched), watched
}

func noteKept(ctx context.Context, err error) {
	if watched, ok := ctx.Value(keptSessionsKey{}).(*keptSessions); ok && err != nil {
		watched.kept = true
	}
}

var _ localaccount.SessionRevoker = kernelRevoker{}

func (r kernelRevoker) RevokeUserSessions(ctx context.Context, id account.UserID) (int, error) {
	n, err := r.sessions.RevokeUser(ctx, accountID(id), database.SessionRevokeCredentials)
	noteKept(ctx, err)
	return int(n), err
}

// RevokeOtherSessions 只有补邮箱时留下手里这一条；换口令一律全部退出，⛔ 不走这里
func (r kernelRevoker) RevokeOtherSessions(ctx context.Context, id account.UserID, keep string) (int, error) {
	n, err := r.sessions.RevokeOthers(ctx, accountID(id), keep, database.SessionRevokeCredentials)
	return int(n), err
}

func (r kernelRevoker) RevokeSessionsCreatedBefore(ctx context.Context, before time.Time) (int, error) {
	n, err := r.sessions.RevokeCreatedBefore(ctx, before, database.SessionRevokeCredentials)
	return int(n), err
}

// settleTime 口令已经换了之后，给这台设备建会话、收回不该留下的会话最多用多久（不随请求取消）
const settleTime = 10 * time.Second

func settling(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), settleTime)
}

// startSession 内核说登录通过了：建我们自己的会话，再看一次口令还是不是刚才比对的那一份。
// 换过了就收回刚建的会话、当口令不对：不然会留下一条改口令之后仍有效的、旧口令登进来的登录
func (a *LocalAccounts) startSession(ctx context.Context, step *localaccount.Step, checked *checkedPassword, client Client) (*SignedIn, error) {
	auth, err := finished(ctx, step)
	if err != nil {
		return nil, err
	}
	user, err := a.user(ctx, auth.UserID)
	if err != nil {
		return nil, err
	}
	tokens, err := a.cfg.Sessions.Start(ctx, user, session.SignIn{Method: database.AuthMethodPassword, At: auth.At})
	if err != nil {
		return nil, sessionProblem(err)
	}
	current, err := a.passwords.stillCurrent(ctx, *checked)
	if err != nil || !current {
		return nil, a.takeBack(ctx, user.ID, tokens.SessionID, err)
	}
	if err := a.cfg.Users.RecordSignIn(ctx, user.ID, client.Address); err != nil {
		log.WarnContext(ctx, "更新最近登录信息失败", "user_id", user.ID, "err", err)
	}
	return &SignedIn{Tokens: tokens, Device: step.Device}, nil
}

// takeBack 收回一条不该留下的会话；cause 是看不了口令换没换（nil = 换过了）
func (a *LocalAccounts) takeBack(ctx context.Context, userID int64, sessionID string, cause error) error {
	ctx, cancel := settling(ctx)
	defer cancel()
	if err := a.cfg.Sessions.Revoke(ctx, sessionID, database.SessionRevokeCredentials); err != nil {
		log.ErrorContext(ctx, "登录期间口令换过，刚建的会话没有收回", "user_id", userID, "err", err)
		return unavailable("收回会话", err)
	}
	if cause != nil {
		return unavailable("核对口令换没换", cause)
	}
	log.InfoContext(ctx, "登录期间口令换过，这次登录不算", "user_id", userID)
	return localaccount.NewError(localaccount.CodeInvalidCredentials, "登录期间口令换过")
}

// user 建会话要的完整的账号；刚核对完就没有了、停用了的都当停用
func (a *LocalAccounts) user(ctx context.Context, id account.UserID) (*database.User, error) {
	user, err := a.cfg.Users.GetByID(ctx, accountID(id))
	switch {
	case err != nil:
		return nil, unavailable("读账号", err)
	case user == nil || user.Status != database.UserStatusActive:
		return nil, localaccount.NewError(localaccount.CodeAccountDisabled, "账号不可用")
	}
	return user, nil
}

// finished 取出走完的认证结果。现在的策略不产生「登录之后还要做什么」，出现了就是数据或配置不对
func finished(ctx context.Context, step *localaccount.Step) (*localaccount.Authentication, error) {
	if step.State == localaccount.StepDone && step.Done != nil {
		return step.Done, nil
	}
	log.ErrorContext(ctx, "登录之后还有待办，而没有做待办的页面", "state", string(step.State), "actions", fmt.Sprint(step.Actions))
	return nil, localaccount.NewError(localaccount.CodeActionRequired, "登录之后还有待办")
}

// sessionProblem 会话模块的错误换成内核的码（对外只有一套说法）
func sessionProblem(err error) error {
	if errors.Is(err, session.ErrUserInactive) {
		return localaccount.NewError(localaccount.CodeAccountDisabled, "账号不可用")
	}
	return unavailable("建会话", err)
}

// unavailable 库读写失败：带上原因给日志，对外是「暂时不可用」
func unavailable(what string, err error) error {
	return fmt.Errorf("%s: %w: %w", what, localaccount.NewError(localaccount.CodeLookupUnavailable, "暂时不可用"), err)
}
