package operations

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// 成员名单：加进来，改邮箱（邮箱不变就是让他重新注册）。放不放进来的判断在 auth/membership。

// ErrBadMemberInput 加成员、改邮箱时填的不合格（*model.InputProblem 的 Kind）
var ErrBadMemberInput = errors.New("成员的内容不合格")

// MemberRoster 成员名单里管理员要的几样（auth/membership.Membership 满足）
type MemberRoster interface {
	InTx(ctx context.Context, do func(on database.Queryer) error) error
	Add(ctx context.Context, on database.Queryer, members []database.NewMember) ([]bool, error)
	ResetSignIn(ctx context.Context, on database.Queryer, userID int64, email string) error
}

// MemberNotices 名单上的事要告诉本人的。没有发信的安装是 nil
type MemberNotices interface {
	// EmailChanged 管理员把他的邮箱从 was 换成了 now（两个一样 = 让他重新注册）：寄到 was，免得他不知道自己的账号被动过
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
		normalized, ok := memberEmail(email)
		if !ok {
			results[i] = model.MemberAdded{Email: email, Result: model.MemberEmailInvalid}
			continue
		}
		results[i] = model.MemberAdded{Email: normalized, Result: model.MemberAlreadyListed}
		members, at = append(members, database.NewMember{Email: normalized, Role: role, AddedByID: by.UserID, AddedBy: operator.FriendlyLabel()}), append(at, i)
	}
	err = s.roster.InTx(ctx, func(on database.Queryer) error {
		added, err := s.roster.Add(ctx, on, members)
		for i, ok := range added {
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

// maxEmailBytes 邮箱最长多少字节（RFC 5321 的路径上限）
const maxEmailBytes = 254

// memberEmail 名单上的写法；不是一个邮箱（带着名字的、域名里没有点的也不算）时 ok 为假
func memberEmail(raw string) (email string, ok bool) {
	email = database.NormalizeEmail(raw)
	parsed, err := mail.ParseAddress(email)
	return email, err == nil && parsed.Address == email && len(email) <= maxEmailBytes && strings.Contains(email[strings.LastIndexByte(email, '@'):], ".")
}

// ChangeMemberEmail 改一个人的邮箱：他现在的登录方式全部不算数，要用新邮箱重新注册一次，记录与等级都留着。
// email 和原来一样 = 让他重新注册。不能对自己、对管理员（先把他降下来）。
//
// 次序：先退出登录、断开程序（没做成就停在这里，别的都没动），再在一个事务里清掉口令与外部身份、换邮箱、把登录再作废一次，最后再断一次程序。
// 停在哪一步都不会出现「旧密码作废了，旧登录还能用」；后一次断程序管的是两步之间恰好又连上来的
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
	normalized, ok := memberEmail(email)
	if !ok {
		return model.NewInputProblem(ErrBadMemberInput, "email", "format", nil, "邮箱格式不对")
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
	if s.notices != nil && target.Email != "" {
		s.notices.EmailChanged(ctx, target.Email, normalized)
	}
	if err := s.programs.DisconnectAll(ctx, userID); err != nil {
		return &model.ProgramsKept{Err: err}
	}
	return nil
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
