package membership

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master/store/database"
)

// Membership Roster 的实现
type Membership struct{ members database.MemberRepository }

// NewMembership 创建 Membership
func NewMembership(members database.MemberRepository) *Membership {
	return &Membership{members: members}
}

var _ Roster = (*Membership)(nil)

func (m *Membership) InTx(ctx context.Context, do func(on database.Queryer) error) error {
	return m.members.InTx(ctx, do)
}

func (m *Membership) Find(ctx context.Context, on database.Queryer, email string) (Standing, error) {
	user, err := m.members.FindByEmail(ctx, on, email)
	if err != nil {
		return Standing{}, fmt.Errorf("查名单: %w", err)
	}
	return standingOf(user), nil
}

func standingOf(user *database.User) Standing {
	if user == nil {
		return Standing{}
	}
	s := Standing{UserID: user.ID, Registered: user.RegisteredAt != nil, Disabled: user.Status != database.UserStatusActive, Unconfirmed: user.EmailUnconfirmed()}
	switch {
	case user.Kind == database.UserKindSocial:
		s.Method, s.Upstream = External, user.Upstream
	case s.Registered:
		s.Method = Password
	}
	return s
}

// refusal 占不到的时候说清为什么。都说不出来 = 口令已经存下、注册时间还没记上（中间断了），也是用口令注册过
func (s Standing) refusal() *Refused {
	switch {
	case s.UserID == 0:
		return &Refused{Reason: NotListed}
	case s.Disabled:
		return &Refused{Reason: Disabled}
	case s.Method == External:
		return &Refused{Reason: RegisteredWithExternal, Upstream: s.Upstream}
	}
	return &Refused{Reason: RegisteredWithPassword}
}

func (m *Membership) Add(ctx context.Context, on database.Queryer, members []database.NewMember) ([]bool, error) {
	added := make([]bool, len(members))
	for i, member := range members {
		id, err := m.members.Add(ctx, on, member)
		if err != nil {
			return nil, fmt.Errorf("加进名单: %w", err)
		}
		added[i] = id != 0
	}
	return added, nil
}

// RegisterExternal 先占、占不到再查为什么：⛔ 不先查再占，两个人抢同一行时会都以为占到了
func (m *Membership) RegisterExternal(ctx context.Context, on database.Queryer, email string, user *database.SocialUser, identity *database.SocialIdentity) error {
	claimed, err := m.members.ClaimExternal(ctx, on, email, user, identity)
	if err != nil || claimed {
		return err
	}
	standing, err := m.Find(ctx, on, email)
	if err != nil {
		return err
	}
	return standing.refusal()
}

func (m *Membership) RegisterLocal(ctx context.Context, on database.Queryer, userID int64, email string) error {
	claimed, err := m.members.ClaimLocal(ctx, on, userID, email)
	if err != nil {
		return fmt.Errorf("记下注册的时间: %w", err)
	}
	if claimed {
		return nil
	}
	standing, err := m.Find(ctx, on, email)
	if err != nil {
		return err
	}
	return standing.refusal()
}

func (m *Membership) Rejoin(ctx context.Context, on database.Queryer, userID int64, email string) (*Rejoined, error) {
	taken, err := m.members.Absorb(ctx, on, userID, email)
	if err != nil || taken == nil {
		return nil, err
	}
	after, err := m.members.FindByEmail(ctx, on, email)
	if err != nil || after == nil {
		return nil, fmt.Errorf("读并好之后的账号（%v）: %w", after != nil, err)
	}
	return &Rejoined{Role: after.Role, AddedBy: taken.AddedBy}, nil
}

func (m *Membership) ResetSignIn(ctx context.Context, on database.Queryer, userID int64, email string) error {
	return m.members.ResetSignIn(ctx, on, userID, email)
}

func (m *Membership) SwitchToPassword(ctx context.Context, on database.Queryer, userID int64) error {
	return m.members.SwitchToLocal(ctx, on, userID)
}
