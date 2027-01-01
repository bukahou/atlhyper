package localaccounts

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/bukahou/akasha/pkg/idp/account"
	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 管理员那一面。⛔ 这里不判断「谁能对谁做」：能发设定码就等于能变成那个人，判断集中在 service/operations 的成员管理里；
// 另一个调用方是只有进得了容器的人跑得了的子命令

// RefuseSetupCode 能不能给 target 发设定码：空 = 能；不能时说明为什么。只给还没注册的：注册过的人，密码归他自己，
// 拿着设定码就能登录成他
func RefuseSetupCode(operatorID int64, target *database.User) model.MemberProtection {
	switch {
	case target.ID == operatorID:
		return model.ProtectedSelf
	case target.Kind != database.UserKindLocal:
		return model.ProtectedSocial
	case target.RegisteredAt != nil:
		return model.ProtectedRegistered
	}
	return ""
}

// IssueSetupCode 发一个一次性的设定码，以前发的作废。码用掉之前，旧口令照样能登；revokeNow = 旧口令当场作废，他的登录全部退出。
// actorID 为 0 = 不是网页上的管理员（子命令）
func (a *LocalAccounts) IssueSetupCode(ctx context.Context, actorID, userID int64, revokeNow bool) (*SetupCode, error) {
	if actorID != 0 {
		ctx = localaccount.WithActor(ctx, kernelID(actorID))
	}
	if err := a.letEmailSignIn(ctx, userID); err != nil {
		return nil, err
	}
	ctx, old := watchSessions(ctx)
	// 说成邀请：已经有口令的，内核自己按重置处理
	issued, err := a.kernel.Admin.IssueSetupCode(ctx, localaccount.SetupRequest{UserID: kernelID(userID),
		Reason: localaccount.SetupInvite, Delivery: localaccount.SetupReturn, RevokeNow: revokeNow})
	if err != nil {
		return nil, err
	}
	programsKept := revokeNow && !a.disconnectPrograms(ctx, userID)
	return &SetupCode{Username: issued.Identifier, Code: issued.Code, Link: a.setPasswordLink(issued.Identifier, issued.Code),
		ExpiresAt: issued.ExpiresAt, EndedSessions: issued.RevokedSessions, SessionsKept: old.kept, ProgramsKept: programsKept}, nil
}

// letEmailSignIn 没有账号名的人只能凭邮箱登录，而内核只按标着「能拿来登录」的找人：发码之前标上。邮箱是管理员当成钥匙写进名单的，
// 码也由管理员交给他。有账号名的不标：码是别人转交的，不证明邮箱是他的
func (a *LocalAccounts) letEmailSignIn(ctx context.Context, userID int64) error {
	user, err := a.cfg.Users.GetByID(ctx, userID)
	if err != nil {
		return unavailable("读账号", err)
	}
	if user == nil || user.Username != "" || user.Email == "" || user.EmailVerified {
		return nil // 没有这个本地账号的，由内核说
	}
	if _, err := a.cfg.Users.UseEmailToSignIn(ctx, userID, user.Email); err != nil {
		return unavailable("标上邮箱能拿来登录", err)
	}
	return nil
}

func (a *LocalAccounts) setPasswordLink(username, code string) string {
	return strings.TrimSuffix(a.cfg.PublicURL, "/") + SetPasswordPath + "#" + url.Values{"username": {username}, "code": {code}}.Encode()
}

// DiscardSetupCodes 作废这个人还没用掉的设定码
func (a *LocalAccounts) DiscardSetupCodes(ctx context.Context, userID int64) error {
	if _, err := a.codes.DeleteCodesBySubject(ctx, string(kernelID(userID))); err != nil {
		return unavailable("作废设定码", err)
	}
	return nil
}

// Unlock 解开这个本地账号的锁定（他能拿来登录的每个名字都解开）
func (a *LocalAccounts) Unlock(ctx context.Context, actorID int64, target *database.User) error {
	name := localaccount.Identifier{Kind: localaccount.IdentifierUsername, Value: target.Username}
	if target.Username == "" {
		name = localaccount.Identifier{Kind: localaccount.IdentifierEmail, Value: target.Email}
	}
	return a.kernel.Admin.Unlock(localaccount.WithActor(ctx, kernelID(actorID)), name)
}

// Delete 删一个本地账号，连同它的口令、设定码与会话。disable 先停用它（带着「至少留一个管理员」的条件），返回错误就什么都不动
func (a *LocalAccounts) Delete(ctx context.Context, actorID, userID int64, disable func(ctx context.Context) error) error {
	hooks := localaccount.DeleteHooks{Before: func(ctx context.Context, _ account.UserID) error { return disable(ctx) }}
	_, err := a.kernel.Admin.DeleteAccount(localaccount.WithActor(ctx, kernelID(actorID)), kernelID(userID), hooks)
	if err != nil {
		return fmt.Errorf("删除本地账号: %w", err)
	}
	return nil
}
