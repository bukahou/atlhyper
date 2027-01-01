package localaccounts

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/bukahou/akasha/pkg/idp/account"
	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/atlhyper_master/store/database"
)

// localUsers 交给内核的账号存储。仓库的每条语句都限定在本地账号那一种：第三方账号读不到、按用户名与邮箱找不到，
// 所以谁都没法给它设上口令
type localUsers struct {
	repo database.LocalAccountRepository
}

var (
	_ localaccount.UserReader       = localUsers{}
	_ localaccount.IdentifierStore  = localUsers{}
	_ localaccount.LocalUserCreator = localUsers{}
	_ account.Eraser                = localUsers{}
)

func (s localUsers) GetLocalUser(ctx context.Context, id account.UserID) (*account.User, error) {
	u, err := s.repo.GetByID(ctx, accountID(id))
	if err != nil || u == nil {
		return nil, err
	}
	return &account.User{ID: kernelID(u.ID), Username: u.Username, Email: u.Email, EmailVerified: u.EmailVerified, Name: u.DisplayName,
		Enabled: u.Status == database.UserStatusActive}, nil
}

// FindByIdentifier 凭寄到邮箱的码设口令时（byCode），这个邮箱是谁由成员名单定，不再按「能拿来登录的邮箱」找：
// 没设过口令的，名单上那一行可能已经标着能拿来登录（发过注册链接），照实说找到了的话内核会当成邮箱有人用、不发码
func (s localUsers) FindByIdentifier(ctx context.Context, id localaccount.Identifier) (localaccount.IdentifierOwner, bool, error) {
	if who := byCodeOf(ctx); who != nil && id.Kind == localaccount.IdentifierEmail {
		return localaccount.IdentifierOwner{UserID: kernelID(who.userID), Verified: true}, who.userID != 0 && !who.first, nil
	}
	if added := addingEmailOf(ctx); added != "" && id.Kind == localaccount.IdentifierEmail && database.NormalizeEmail(id.Value) != added {
		return localaccount.IdentifierOwner{}, false, errOtherAddress
	}
	var u *database.User
	var err error
	switch id.Kind {
	case localaccount.IdentifierUsername:
		u, err = s.repo.GetByUsername(ctx, id.Value)
	case localaccount.IdentifierEmail:
		u, err = s.findByEmail(ctx, id.Value)
	}
	if err != nil || u == nil {
		return localaccount.IdentifierOwner{}, false, err
	}
	return localaccount.IdentifierOwner{UserID: kernelID(u.ID), Verified: true}, true, nil
}

// findByEmail 内核把带 @ 的登录名都当成邮箱来找。以前按别的规则起的账号名里可以有 @：邮箱对不上时再按账号名找一次
func (s localUsers) findByEmail(ctx context.Context, name string) (*database.User, error) {
	u, err := s.repo.GetByVerifiedEmail(ctx, name)
	if err != nil || u != nil {
		return u, err
	}
	return s.repo.GetByUsername(ctx, name)
}

func (s localUsers) ListIdentifiers(ctx context.Context, id account.UserID) ([]localaccount.IdentifierInfo, error) {
	u, err := s.repo.GetByID(ctx, accountID(id))
	if err != nil || u == nil {
		return nil, err
	}
	var out []localaccount.IdentifierInfo
	if u.Username != "" {
		out = append(out, localaccount.IdentifierInfo{Kind: localaccount.IdentifierUsername, Value: u.Username, Verified: true})
	}
	if u.Email != "" {
		who := byCodeOf(ctx) // 名单上的邮箱，正要拿寄过去的码证明：能寄
		out = append(out, localaccount.IdentifierInfo{Kind: localaccount.IdentifierEmail, Value: u.Email, Verified: u.EmailVerified || who != nil && who.userID == u.ID})
	}
	return out, nil
}

func (s localUsers) SaveIdentifier(ctx context.Context, id account.UserID, info localaccount.IdentifierInfo) error {
	switch info.Kind {
	case localaccount.IdentifierUsername:
		return takenAsCode(s.repo.SetUsername(ctx, accountID(id), info.Value))
	case localaccount.IdentifierEmail:
		if addingEmailOf(ctx) != "" { // 本人补一个：只在他还没有的时候
			return takenAsCode(s.repo.AddEmail(ctx, accountID(id), info.Value))
		}
		return takenAsCode(s.repo.SetEmail(ctx, accountID(id), info.Value, info.Verified))
	}
	return fmt.Errorf("不认识的标识种类 %q", info.Kind)
}

// accountData 建号时内核原样交回来的、只有本系统懂的那一样
type accountData struct{ role int }

// CreateLocalUser 名单上的人凭验证码设第一个口令时，内核说的「建号」就是认下名单里已有的那一行，⛔ 不插新行；
// 只有启动时建第一个管理员才真的插一行
func (s localUsers) CreateLocalUser(ctx context.Context, nu localaccount.NewLocalUser) (account.UserID, error) {
	if who := byCodeOf(ctx); who != nil && who.first {
		return s.claimListed(ctx, who)
	}
	data, ok := nu.AppData.(accountData)
	if !ok {
		return "", errors.New("建号没有带等级")
	}
	u := &database.User{Username: nu.Username, DisplayName: nu.Name, Email: nu.Email, EmailVerified: nu.EmailVerified,
		Role: data.role, Status: database.UserStatusActive}
	if err := s.repo.Create(ctx, u); err != nil {
		return "", takenAsCode(err)
	}
	return kernelID(u.ID), nil
}

func (s localUsers) claimListed(ctx context.Context, who *byCode) (account.UserID, error) {
	still, err := s.repo.UseEmailToSignIn(ctx, who.userID, who.email)
	switch {
	case err != nil:
		return "", err
	case !still: // 查名单之后，那一行停用了、删了、换了邮箱，或被外部账号占走了
		return "", localaccount.NewError(localaccount.CodeEmailTaken, "名单里的这一行已经不能这样注册")
	}
	return kernelID(who.userID), nil
}

// takenAsCode 撞了唯一约束的错误换成内核认得的
func takenAsCode(err error) error {
	switch {
	case errors.Is(err, database.ErrUsernameTaken):
		return localaccount.NewError(localaccount.CodeUsernameTaken, "用户名已被占用")
	case errors.Is(err, database.ErrEmailTaken):
		return localaccount.NewError(localaccount.CodeEmailTaken, "邮箱已被占用")
	}
	return err
}

// errNotLocal 拿别的种类的账号来删
var errNotLocal = errors.New("不是本地账号")

// MarkDeleting 删人的第一步：停用。已经没有了的什么都不做（删到一半再来一次会走到）
func (s localUsers) MarkDeleting(ctx context.Context, id account.UserID) error {
	n := accountID(id)
	if n == 0 {
		return errNotLocal
	}
	return s.repo.Disable(ctx, n)
}

func (s localUsers) DeleteUser(ctx context.Context, id account.UserID) error {
	return s.repo.Delete(ctx, accountID(id))
}

// kernelID、accountID 我们的整数编号与内核的字符串编号互换。不是我们发出去的编号（含空串）换成 0：
// 照样去库里查一次、查不到人（编号从 1 开始）
func kernelID(id int64) account.UserID { return account.UserID(strconv.FormatInt(id, 10)) }

func accountID(id account.UserID) int64 {
	n, err := strconv.ParseInt(string(id), 10, 64)
	if err != nil || kernelID(n) != id {
		return 0
	}
	return n
}

// FindByLoginName 登录时填的名字对得上哪个本地账号（原文与小写各找一次，与内核找人的写法一致）；对不上返回 (nil, nil)
func (a *LocalAccounts) FindByLoginName(ctx context.Context, name string) (*database.User, error) {
	if strings.Contains(name, "@") {
		return localUsers{a.cfg.Users}.findByEmail(ctx, name)
	}
	u, err := a.cfg.Users.GetByUsername(ctx, name)
	if canonical := strings.ToLower(strings.TrimSpace(name)); err == nil && u == nil && canonical != name {
		return a.cfg.Users.GetByUsername(ctx, canonical)
	}
	return u, err
}
