package localaccounts

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/bukahou/akasha/pkg/idp/account"
	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// 管理员那一面。⛔ 这里不判断「谁能对谁做」：能发设定码就等于能变成那个人，判断集中在 service/operations 的成员管理里；
// 另一个调用方是只有进得了容器的人跑得了的子命令

// Create 建一个还没有口令的本地账号
func (a *LocalAccounts) Create(ctx context.Context, actorID int64, n NewAccount) (int64, error) {
	id, err := a.kernel.Admin.CreateAccount(localaccount.WithActor(ctx, kernelID(actorID)), localaccount.AdminCreate{
		Username: n.Username, Email: n.Email, Name: n.DisplayName, AppData: accountData{role: n.Role}})
	return accountID(id), err
}

// RefuseSetupCode 能不能给 target 发设定码：空 = 能；不能时说明为什么。拿着设定码就能登录成那个人，
// 所以自己（该去改密码，要交现在的密码）、别的管理员都不行；用外部账号登录的没有密码
func RefuseSetupCode(operatorID int64, target *database.User) model.MemberProtection {
	switch {
	case target.ID == operatorID:
		return model.ProtectedSelf
	case target.Role == database.UserRoleAdmin:
		return model.ProtectedAdmin
	case target.Kind != database.UserKindLocal:
		return model.ProtectedSocial
	}
	return ""
}

// IssueSetupCode 发一个一次性的设定码，以前发的作废。码用掉之前，旧口令照样能登；revokeNow = 旧口令当场作废，他的登录全部退出。
// actorID 为 0 = 不是网页上的管理员（子命令）
func (a *LocalAccounts) IssueSetupCode(ctx context.Context, actorID, userID int64, revokeNow bool) (*SetupCode, error) {
	if actorID != 0 {
		ctx = localaccount.WithActor(ctx, kernelID(actorID))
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

// Unlock 解开这个登录名的锁定
func (a *LocalAccounts) Unlock(ctx context.Context, actorID int64, username string) error {
	return a.kernel.Admin.Unlock(localaccount.WithActor(ctx, kernelID(actorID)), localaccount.Identifier{Kind: localaccount.IdentifierUsername, Value: username})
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
