package operations

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"AtlHyper/atlhyper_master/auth/membership"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 成员名单：加进来，改邮箱（邮箱不变就是让他重新注册）。放不放进来的判断在 auth/membership。

// ErrBadMemberInput 加成员、改邮箱时填的不合格（*model.InputProblem 的 Kind）
var ErrBadMemberInput = errors.New("成员的内容不合格")

// MemberRoster 成员名单里管理员要的几样（auth/membership.Membership 满足）
type MemberRoster interface {
	InTx(ctx context.Context, do func(on database.Queryer) error) error
	Find(ctx context.Context, on database.Queryer, email string) (membership.Standing, error)
	Add(ctx context.Context, on database.Queryer, members []database.NewMember) ([]bool, error)
	ResetSignIn(ctx context.Context, on database.Queryer, userID int64, email string) error
}

// MemberMail 给成员寄信那一面（auth/accountmail.Mailer 满足）
type MemberMail interface {
	// Configured 配没配发信
	Configured(ctx context.Context) (bool, error)
	// EmailChanged 管理员把他的邮箱从 was 换成了 now（两个一样 = 让他重新注册）：寄到 was，免得他不知道自己的账号被动过。没配发信时不要调
	EmailChanged(ctx context.Context, was, now string)
}

// AddMembers 把几个邮箱加进名单，都是 role 级；逐个回结果，次序同 emails。加不成（写不进库）时一个都不加
func (s *UserService) AddMembers(ctx context.Context, by model.Operator, emails []string, role int) ([]model.MemberAdded, error) {
	switch {
	case len(emails) == 0:
		return nil, model.NewInputProblem(ErrBadMemberInput, "emails", "required", nil, "至少填一个邮箱")
	case len(emails) > model.MaxMembersPerAdd:
		return nil, model.NewInputProblem(ErrBadMemberInput, "emails", "too_many", map[string]any{"max": model.MaxMembersPerAdd}, "一次加得太多")
	case !slices.Contains(model.MemberRoles(), role):
		return nil, model.NewInputProblem(ErrBadMemberInput, "role", "range", nil, "role 取 1–3")
	case role == database.UserRoleAdmin:
		if err := s.identity.Require(by); err != nil {
			return nil, err
		}
	}
	operator, err := s.member(ctx, by.UserID)
	if err != nil {
		return nil, err
	}
	results := make([]model.MemberAdded, len(emails))
	var members []database.NewMember
	var at []int // members 各是第几个
	for i, email := range emails {
		normalized, ok := membership.ParseEmail(email)
		if !ok {
			results[i] = model.MemberAdded{Email: email, Result: model.MemberEmailInvalid}
			continue
		}
		results[i] = model.MemberAdded{Email: normalized, Result: model.MemberAlreadyListed}
		members, at = append(members, database.NewMember{Email: normalized, Role: role, AddedByID: by.UserID, AddedBy: operator.FriendlyLabelInside()}), append(at, i)
	}
	err = s.roster.InTx(ctx, func(on database.Queryer) error {
		added, err := s.roster.Add(ctx, on, members)
		for i, ok := range added {
			results[at[i]].Result = model.MemberAlreadyListed // 事务被退回重做时，上一次的不算
			if ok {
				results[at[i]].Result = model.MemberAddedNew
			}
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return results, nil
}

// ChangeMemberEmail 改一个人的邮箱：他现在的登录方式全部不算数，要用新邮箱重新注册一次，记录与等级都留着。
// email 和原来一样 = 让他重新注册。不能对自己、对管理员（先把他降下来）。
//
// 次序：先看新邮箱有没有人用（有就停在这里；这之后才被人占走的，由名单的唯一约束拦下）；再退出登录、断开程序（没做成就停在这里，
// 别的都没动）；再在一个事务里清掉口令与外部身份、换邮箱、把登录再作废一次；最后再断一次程序。停在哪一步都不会出现「旧密码作废了，旧登录还能用」；后一次断程序管的是两步之间恰好又连上来的
func (s *UserService) ChangeMemberEmail(ctx context.Context, by model.Operator, userID int64, email string) error {
	if err := s.identity.Require(by); err != nil {
		return err
	}
	target, err := s.member(ctx, userID)
	switch {
	case err != nil:
		return err
	case userID == by.UserID:
		return &model.MemberProtected{Reason: model.ProtectedSelf}
	case target.Role == database.UserRoleAdmin:
		return &model.MemberProtected{Reason: model.ProtectedAdmin}
	}
	normalized, ok := membership.ParseEmail(email)
	if !ok {
		return model.NewInputProblem(ErrBadMemberInput, "email", "format", nil, "邮箱格式不对")
	}
	if err := s.refuseTaken(ctx, normalized, userID); err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	if err := s.endEverything(ctx, userID); err != nil {
		return err
	}
	err = s.roster.InTx(ctx, func(on database.Queryer) error { return s.roster.ResetSignIn(ctx, on, userID, normalized) })
	switch {
	case errors.Is(err, database.ErrMemberIsAdmin): // 这期间刚成了管理员
		return &model.MemberProtected{Reason: model.ProtectedAdmin}
	case err != nil:
		return fmt.Errorf("换邮箱: %w", err)
	}
	s.tellOldAddress(ctx, target, normalized)
	if err := s.programs.DisconnectAll(ctx, userID); err != nil {
		return &model.ProgramsKept{Err: err}
	}
	return nil
}

// refuseTaken 名单里有别人用着 email
func (s *UserService) refuseTaken(ctx context.Context, email string, userID int64) error {
	return s.roster.InTx(ctx, func(on database.Queryer) error {
		standing, err := s.roster.Find(ctx, on, email)
		if err == nil && standing.UserID != 0 && standing.UserID != userID {
			err = database.ErrEmailTaken
		}
		return err
	})
}

// tellOldAddress 他的账号被动过，寄到旧邮箱说一声。还没注册过的不寄：没有登录可退、没有密码作废，多半是把写错的邮箱改对，
// 旧的那个是别人的
func (s *UserService) tellOldAddress(ctx context.Context, was *database.User, now string) {
	if was.Email == "" || was.RegisteredAt == nil {
		return
	}
	configured, err := s.mail.Configured(ctx)
	if err != nil {
		memberLog.ErrorContext(ctx, "换了他的邮箱，不知道能不能寄信，没给旧邮箱通知", "user_id", was.ID, "err", err)
	}
	if configured {
		s.mail.EmailChanged(ctx, was.Email, now)
	}
}

func (s *UserService) endEverything(ctx context.Context, userID int64) error {
	if _, err := s.sessions.RevokeUser(ctx, userID, database.SessionRevokeSignInReset); err != nil {
		return &model.SessionsKept{Err: err}
	}
	if err := s.programs.DisconnectAll(ctx, userID); err != nil {
		return &model.ProgramsKept{Err: err}
	}
	return nil
}
