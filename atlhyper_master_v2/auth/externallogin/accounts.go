package externallogin

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/bukahou/akasha/pkg/idp/account"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/membership"
)

// socialAccounts 交给内核的账号存储：把第三方账号的仓库映射成 account.Store。
// 仓库的每条语句都限定在第三方那一种，本地账号与服务账号对它不存在；
// ⛔ 不拿它当以后本地账号的读取用（两种账号的读取不能是同一个类型）
type socialAccounts struct {
	repo    database.SocialAccountRepository
	members Members
	// upstream 建号时记在账号上的上游名（交来的 Provider 是身份键，不是给人看的）
	upstream string
}

var _ account.Store = (*socialAccounts)(nil)

func (s *socialAccounts) GetIdentity(ctx context.Context, issuer, subject string) (*account.FederatedIdentity, error) {
	i, err := s.repo.FindIdentity(ctx, issuer, subject)
	if err != nil || i == nil {
		return nil, err
	}
	return &account.FederatedIdentity{ID: i.ID, UserID: kernelID(i.UserID), Provider: i.Issuer, Subject: i.Subject, Email: i.Email, CreatedAt: i.CreatedAt}, nil
}

func (s *socialAccounts) GetUserByID(ctx context.Context, id account.UserID) (*account.User, error) {
	u, err := s.repo.GetByID(ctx, accountID(id))
	if err != nil || u == nil {
		return nil, err
	}
	// 邮箱和名单对不上的在这里照样算能用，由 recheckEmail 判（为什么见 listed.go）
	return &account.User{ID: kernelID(u.ID), InternalID: u.InternalID, Username: u.Username, Email: u.Email, EmailVerified: u.EmailVerified,
		Name: u.DisplayName, AvatarURL: u.AvatarURL, Enabled: u.Status == database.UserStatusActive}, nil
}

func (s *socialAccounts) ExistsUsername(ctx context.Context, username string) (bool, error) {
	return s.repo.UsernameTaken(ctx, username)
}

// CreateUserWithIdentity 第一次来的人：不建新的账号，占住名单里他的那一行。名单不放他进来的，内核当成「不准建号」、不记成出错，
// 为什么记在 visit 里
func (s *socialAccounts) CreateUserWithIdentity(ctx context.Context, u *account.User, fi *account.FederatedIdentity) error {
	if u.Username != "" { // 装配时用的是内核的默认：不起。账号名归名单上的那一行
		return errors.New("第三方账号不起用户名")
	}
	user := &database.SocialUser{InternalID: u.InternalID, Upstream: s.upstream,
		SocialProfile: database.SocialProfile{DisplayName: u.Name, Email: u.Email, EmailVerified: u.EmailVerified, AvatarURL: u.AvatarURL}}
	identity := &database.SocialIdentity{Issuer: fi.Provider, Subject: fi.Subject, Email: fi.Email}
	err := s.members.InTx(ctx, func(on database.Queryer) error {
		return s.members.RegisterExternal(ctx, on, u.Email, user, identity)
	})
	var refused *membership.Refused
	switch {
	case errors.Is(err, database.ErrInternalIDTaken):
		return fmt.Errorf("%w: %w", account.ErrInternalIDTaken, err)
	case errors.As(err, &refused):
		visitOf(ctx).refused = refused
		return fmt.Errorf("%w: %w", account.ErrNotAdmitted, err)
	case err != nil:
		return err
	}
	u.ID = kernelID(user.ID)
	fi.ID, fi.UserID, fi.CreatedAt = identity.ID, u.ID, identity.CreatedAt
	return nil
}

func (s *socialAccounts) UpdateProfile(ctx context.Context, id account.UserID, p account.Profile) error {
	return s.repo.UpdateProfile(ctx, accountID(id), database.SocialProfile{DisplayName: p.Name, Email: p.Email, EmailVerified: p.EmailVerified, AvatarURL: p.AvatarURL})
}

// kernelID、accountID 我们的整数编号与内核的字符串编号互换。不是我们发出去的编号换成 0：没有这个人（编号从 1 开始）
func kernelID(id int64) account.UserID { return account.UserID(strconv.FormatInt(id, 10)) }

func accountID(id account.UserID) int64 {
	n, err := strconv.ParseInt(string(id), 10, 64)
	if err != nil || kernelID(n) != id {
		return 0
	}
	return n
}
