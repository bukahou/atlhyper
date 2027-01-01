package localaccounts

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/accountmail"
	"AtlHyper/atlhyper_master_v2/auth/membership"
)

// PasswordBy 本人改口令凭什么
type PasswordBy string

const (
	ByMailCode PasswordBy = "code"    // 寄到自己邮箱的验证码
	ByCurrent  PasswordBy = "current" // 现在的口令：没有证明过的邮箱，或没有配发信
	ByNothing  PasswordBy = "none"    // 没有口令可改
)

// OwnAccount 本人能改自己账号上的哪几样
type OwnAccount struct {
	CanRename  bool
	PasswordBy PasswordBy
	// CanAddEmail 能不能自己补一个邮箱：没有的，或有而没证明过是他的；要配了发信
	CanAddEmail bool
	// EmailUnconfirmed 名单上记着的邮箱还没证明过是他的（database.User.EmailUnconfirmed）
	EmailUnconfirmed bool
	// SuggestedEmail 补的时候预先填好的：记着而没证明过的那个，要像个邮箱；没有为空
	SuggestedEmail string
}

// OwnAccount 见 OwnAccount 类型；服务账号、用外部账号登录的什么都改不了
func (a *LocalAccounts) OwnAccount(ctx context.Context, user *database.User) (OwnAccount, error) {
	if user.Kind != database.UserKindLocal {
		return OwnAccount{PasswordBy: ByNothing}, nil
	}
	mail, err := a.mailConfigured(ctx)
	if err != nil {
		return OwnAccount{}, unavailable("读发信设置", err)
	}
	own := OwnAccount{CanRename: true, PasswordBy: ByCurrent, CanAddEmail: mail && mayAddEmail(user), EmailUnconfirmed: user.EmailUnconfirmed()}
	if mail && !own.CanAddEmail {
		own.PasswordBy = ByMailCode
	}
	if address, ok := membership.ParseEmail(user.Email); ok && own.EmailUnconfirmed {
		own.SuggestedEmail = address
	}
	return own, nil
}

// PasswordProof 改口令凭的那一样：两样恰好给一样
type PasswordProof struct {
	Code    string // 寄到自己邮箱的验证码
	Current string // 现在的口令
}

func (p PasswordProof) by() PasswordBy {
	switch {
	case p.Code != "" && p.Current == "":
		return ByMailCode
	case p.Current != "" && p.Code == "":
		return ByCurrent
	}
	return ByNothing
}

// ownPassword 本人的账号，与他现在改口令该凭什么
func (a *LocalAccounts) ownPassword(ctx context.Context, userID int64) (*database.User, PasswordBy, error) {
	user, err := a.user(ctx, kernelID(userID))
	if err != nil {
		return nil, "", err
	}
	own, err := a.OwnAccount(ctx, user)
	return user, own.PasswordBy, err
}

// MailOwnPasswordCode 往本人自己的邮箱寄一个改口令的码。现在该凭别的 → model.ErrPasswordProofChanged；寄得太勤 → throttled
func (a *LocalAccounts) MailOwnPasswordCode(ctx context.Context, userID int64, language wording.Language, client Client) error {
	user, by, err := a.ownPassword(ctx, userID)
	switch {
	case err != nil:
		return err
	case by != ByMailCode:
		return model.ErrPasswordProofChanged
	}
	who := byCode{userID: user.ID, email: user.Email}
	return a.mailCode(withSource(ctx, client.Address), who, accountmail.ChangePassword, language, client)
}

// ChangePassword 本人改口令：他的登录全部作废，发起的这一条也是，不给新的；连着的外部程序一起断开。
// 改口令多半是因为旧的可能被人知道了，凭旧口令得到的登录一条都不留。
//
// 凭哪一样由现在的情形定（OwnAccount），给错了 → model.ErrPasswordProofChanged：能收到码的人不许只凭旧口令改，
// 不然知道旧口令的人改掉它，本人就只能去找回
func (a *LocalAccounts) ChangePassword(ctx context.Context, userID int64, proof PasswordProof, next string, client Client) (*PasswordChanged, error) {
	if proof.by() == ByNothing {
		return nil, localaccount.NewError(localaccount.CodeInvalidRequest, "验证码与现在的口令要恰好交一样")
	}
	user, by, err := a.ownPassword(ctx, userID)
	switch {
	case err != nil:
		return nil, err
	case proof.by() != by:
		return nil, model.ErrPasswordProofChanged
	}
	ctx, old := watchSessions(withSource(ctx, client.Address))
	change := a.changeByCurrent
	if by == ByMailCode {
		change = a.changeByCode
	}
	device, err := change(ctx, user, proof, next, client)
	if err != nil {
		return nil, err
	}
	ctx, cancel := settling(ctx)
	defer cancel()
	return &PasswordChanged{Device: device, SessionsKept: old.kept, ProgramsKept: !a.disconnectPrograms(ctx, userID)}, nil
}

func (a *LocalAccounts) changeByCurrent(ctx context.Context, user *database.User, proof PasswordProof, next string, client Client) (localaccount.DeviceCredentials, error) {
	if proof.Current == next {
		return "", &localaccount.Error{Code: localaccount.CodePasswordRejected,
			Problems: []localaccount.PasswordProblem{{Field: "password", Problem: localaccount.ProblemSameAsCurrent}}}
	}
	changed, err := a.kernel.Password.Change(ctx, localaccount.PasswordChange{UserID: kernelID(user.ID), Current: proof.Current, New: next, Device: client.Device})
	if err != nil {
		return "", err
	}
	return changed.Device, nil
}

// changeByCode 内核没有「登录着的人凭邮箱里的码改口令」，借它的找回；走完核对改的就是本人的
func (a *LocalAccounts) changeByCode(ctx context.Context, user *database.User, proof PasswordProof, next string, client Client) (localaccount.DeviceCredentials, error) {
	who := byCode{userID: user.ID, email: user.Email}
	step, err := a.kernel.Recovery.Complete(withByCode(ctx, who), localaccount.RecoveryCompletion{Address: user.Email, Code: cleanCode(proof.Code), NewPassword: next, Device: client.Device})
	if err != nil {
		return "", mailCodeProblem(err)
	}
	auth, err := finished(ctx, step)
	if err != nil {
		return "", err
	}
	if accountID(auth.UserID) != user.ID {
		log.ErrorContext(ctx, "凭码改口令，改到的不是本人的账号", "user_id", user.ID, "changed_user_id", accountID(auth.UserID))
		return "", model.ErrMailCodeInvalid
	}
	a.emailProven(ctx, who)
	return step.Device, nil
}

// MaxNameLength 名字最长几个字
const MaxNameLength = 64

// Rename 改自己的名字；不合格 → *model.InputProblem。页面上多半只写名字（database.User.FriendlyLabelInside），所以不许和别人的一样，
// 也不许写得像另一个账号
func (a *LocalAccounts) Rename(ctx context.Context, userID int64, name string) error {
	name = strings.TrimSpace(name)
	bad := func(problem string, params map[string]any, message string) error {
		return model.NewInputProblem(ErrBadAccountInput, "name", problem, params, "%s", message)
	}
	switch {
	case name == "":
		return bad("required", nil, "名字不能为空")
	case utf8.RuneCountInString(name) > MaxNameLength:
		return bad("too_long", map[string]any{"max": MaxNameLength}, "名字太长")
	case database.ReadableName(name) != name:
		return bad("format", nil, "名字里有不能用的字符")
	case database.NameReserved(name):
		return bad("reserved", nil, "名字不能以括号结尾，不能是 # 加数字，不能带 @")
	}
	err := a.cfg.Users.SetDisplayName(ctx, userID, name)
	if errors.Is(err, database.ErrNameTaken) {
		return bad("taken", nil, "已经有人叫这个名字")
	}
	return err
}
