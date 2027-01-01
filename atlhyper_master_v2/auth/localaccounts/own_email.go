package localaccounts

import (
	"context"
	"errors"

	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/accountmail"
)

// 没有邮箱的账号（有成员名单之前建的）给自己补一个；那时填过、没证明过是他的，确认它或换一个，走的是同一条路。
// 证明过的不能自己换：邮箱是名单的一部分，归管理员

type addingEmailKey struct{}

// addingEmailOf 正在补的是哪个邮箱（名单上的写法）；不是在补为空
func addingEmailOf(ctx context.Context) string {
	email, _ := ctx.Value(addingEmailKey{}).(string)
	return email
}

// errOtherAddress 码是寄到别的邮箱的：在另一个页面上又要过一次，填的是别的邮箱
var errOtherAddress = errors.New("码不是寄到这个邮箱的")

func mayAddEmail(user *database.User) bool { return user.Email == "" || user.EmailUnconfirmed() }

// mayAddEmailTo 能给自己补一个的这个人；不能时说为什么
func (a *LocalAccounts) mayAddEmailTo(ctx context.Context, userID int64) (*database.User, error) {
	user, err := a.user(ctx, kernelID(userID))
	if err == nil && !mayAddEmail(user) {
		err = model.ErrEmailAlreadySet
	}
	return user, err
}

// MailOwnEmailCode 往要补的邮箱寄一个码。login 要刚确认过是本人（*model.ReauthRequired）；名单里别人的 → database.ErrEmailTaken
func (a *LocalAccounts) MailOwnEmailCode(ctx context.Context, login Login, email string, language wording.Language, client Client) error {
	address, err := emailInput(email)
	if err != nil {
		return err
	}
	if _, err := a.mayAddEmailTo(ctx, login.UserID); err != nil {
		return err
	}
	if err := a.mailReady(ctx); err != nil {
		return err
	}
	if !a.cfg.Sessions.ConfirmedRecently(login.AuthenticatedAt) {
		return &model.ReauthRequired{Method: model.ReauthPassword}
	}
	standing, err := a.cfg.Roster.Find(ctx, a.cfg.DB, address)
	switch {
	case err != nil:
		return unavailable("查名单", err)
	case standing.UserID != 0 && standing.UserID != login.UserID:
		return database.ErrEmailTaken
	}
	if err := a.mailRoom(ctx, accountmail.AddEmail); err != nil {
		return err
	}
	proof := localaccount.Authentication{UserID: kernelID(login.UserID), At: login.AuthenticatedAt, Level: localaccount.AssuranceAAL1,
		Methods: []localaccount.MethodKind{localaccount.MethodPassword}}
	ctx = accountmail.WithLetter(withSource(ctx, client.Address), accountmail.AddEmail, language)
	return sentTooOften(a.kernel.Identifiers.StartEmailChange(ctx, proof, address))
}

// AddOwnEmail 交寄到 email 的码，把它补到账号上：手里这一条登录留着，别处的退出。
// 要码时已经确认过是本人，码只认这个账号，这里不再问一次。返回换下来的那个（没确认过的），原来没有为空
func (a *LocalAccounts) AddOwnEmail(ctx context.Context, login Login, email, code string) (was string, err error) {
	address, err := emailInput(email)
	if err != nil {
		return "", model.ErrMailCodeInvalid
	}
	user, err := a.mayAddEmailTo(ctx, login.UserID)
	if err != nil {
		return "", err
	}
	ctx = context.WithValue(ctx, addingEmailKey{}, address)
	_, err = a.kernel.Identifiers.ConfirmEmailChange(ctx, localaccount.EmailChangeConfirm{UserID: kernelID(login.UserID), Code: cleanCode(code), KeepSession: login.SessionID})
	switch {
	case errors.Is(err, errOtherAddress), localaccount.CodeOf(err) == localaccount.CodeInvalidCode:
		return "", model.ErrMailCodeInvalid
	case errors.Is(err, database.ErrUserNotFound): // 这期间别处已经补上了一个
		return "", model.ErrEmailAlreadySet
	}
	return user.Email, err
}
