package session

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"AtlHyper/atlhyper_master_v2/auth/opaquetoken"
	"AtlHyper/atlhyper_master_v2/database"
)

// Manager 网页登录的会话（对外唯一入口）
type Manager struct {
	cfg  Config
	repo database.AuthSessionRepository
	now  func() time.Time
}

// NewSessionManager 创建会话管理；期限的取值范围由配置加载时校验
func NewSessionManager(cfg Config, repo database.AuthSessionRepository) *Manager {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Manager{cfg: cfg, repo: repo, now: func() time.Time { return now().UTC() }}
}

// Limits 实际生效的三个期限（启动日志用）
func (m *Manager) Limits() (accessTTL, idleTimeout, maxLifetime time.Duration) {
	return m.cfg.AccessTTL, m.cfg.IdleTimeout, m.cfg.MaxLifetime
}

// Start 登录成功（密码或外部身份）后建一条会话
func (m *Manager) Start(ctx context.Context, user *database.User, in SignIn) (*Tokens, error) {
	return m.open(user, in, func(s *database.AuthSession, tokenHash string) error {
		if err := m.repo.Create(ctx, s, tokenHash); err != nil {
			return fmt.Errorf("建会话: %w", err)
		}
		return nil
	})
}

// Replace 本人又确认了一次身份：把 sessionID 换成新的一条。旧的这期间已经不算数了（别处改了口令、被停用、退出）→ ErrSessionEnded
func (m *Manager) Replace(ctx context.Context, sessionID string, user *database.User, in SignIn) (*Tokens, error) {
	return m.open(user, in, func(s *database.AuthSession, tokenHash string) error {
		replaced, err := m.repo.Replace(ctx, sessionID, s, tokenHash)
		switch {
		case err != nil:
			return fmt.Errorf("%w: 换会话: %v", ErrUnavailable, err)
		case !replaced:
			return ErrSessionEnded
		}
		return nil
	})
}

// open 起一条新会话的内容，由 save 写进库，再签出令牌
func (m *Manager) open(user *database.User, in SignIn, save func(s *database.AuthSession, tokenHash string) error) (*Tokens, error) {
	if !activePerson(user) {
		return nil, ErrUserInactive
	}
	refresh, err := opaquetoken.Generate(refreshTokenPrefix)
	if err != nil {
		return nil, err
	}
	now := m.now()
	authenticatedAt := now
	if !in.At.IsZero() {
		authenticatedAt = in.At.UTC()
	}
	s := &database.AuthSession{
		ID: uuid.NewString(), UserID: user.ID, Method: in.Method, Upstream: in.Upstream, AuthenticatedAt: &authenticatedAt,
		CreatedAt: now, LastUsedAt: now, ExpiresAt: now.Add(m.cfg.MaxLifetime),
	}
	s.IdleExpiresAt = earlier(now.Add(m.cfg.IdleTimeout), s.ExpiresAt)
	if err := save(s, refresh.Hash); err != nil {
		return nil, err
	}
	return m.tokens(s, user, refresh.Plaintext, now)
}

// Refresh 用刷新令牌换一对新的令牌（旧的刷新令牌就此用过）。
// 被拒时返回 *Refused（原因见 Err*）；读写库失败返回 ErrUnavailable
func (m *Manager) Refresh(ctx context.Context, refreshToken string) (*Tokens, error) {
	if refreshToken == "" {
		return nil, &Refused{Err: ErrInvalidToken}
	}
	next, err := opaquetoken.Generate(refreshTokenPrefix)
	if err != nil {
		return nil, err
	}
	now := m.now()
	var refused error
	var rotated database.AuthSession
	use, err := m.repo.UseRefreshToken(ctx, opaquetoken.Hash(refreshToken), now, func(use *database.RefreshTokenUse) database.RefreshDecision {
		s := use.Session
		switch {
		case s.RevokedAt != nil && s.RevokeReason == database.SessionRevokeReplaced:
			refused = ErrSessionReplaced
			return database.RefreshDecision{}
		case s.RevokedAt != nil && s.RevokeReason == revokeReconfirm: // 同一个浏览器的别的标签页刚来过，说法一样
			refused = ErrReconfirm
			return database.RefreshDecision{}
		case s.RevokedAt != nil || !now.Before(s.ExpiresAt) || !now.Before(s.IdleExpiresAt):
			refused = ErrSessionEnded
			return database.RefreshDecision{}
		case !activePerson(use.User):
			refused = ErrUserInactive
			return database.RefreshDecision{Revoke: database.SessionRevokeUserInactive, Now: now}
		case !use.FirstUse && use.Token.UsedAt != nil && now.Sub(*use.Token.UsedAt) > ReuseGrace:
			refused = ErrTokenReused
			return database.RefreshDecision{Revoke: database.SessionRevokeReuse, Now: now}
		case s.Method == database.AuthMethodOIDC && m.cfg.Reconfirm.Due(s.Upstream, authenticatedAt(&s), now):
			refused = ErrReconfirm
			return database.RefreshDecision{Revoke: revokeReconfirm, Now: now}
		}
		rotated = s
		rotated.LastUsedAt, rotated.IdleExpiresAt = now, earlier(now.Add(m.cfg.IdleTimeout), s.ExpiresAt)
		return database.RefreshDecision{Rotate: true, NextHash: next.Hash, Now: now, IdleExpiresAt: rotated.IdleExpiresAt}
	})
	switch {
	case err != nil:
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	case use == nil:
		return nil, &Refused{Err: ErrInvalidToken}
	case refused != nil:
		r := &Refused{Err: refused, User: use.User}
		if refused == ErrReconfirm {
			r.SignInWith = m.cfg.Reconfirm.SignInWith(use.Session.Upstream)
		}
		return nil, r
	}
	return m.tokens(&rotated, use.User, next.Plaintext, now)
}

// End 退出登录：作废这张刷新令牌所在的会话，返回是谁（记审计用）；不认识的令牌、早已作废的会话什么也不做，返回 (nil, nil)
func (m *Manager) End(ctx context.Context, refreshToken string) (*database.User, error) {
	if refreshToken == "" {
		return nil, nil
	}
	s, revoked, err := m.repo.RevokeByTokenHash(ctx, opaquetoken.Hash(refreshToken), m.now(), database.SessionRevokeLogout)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if s == nil || !revoked {
		return nil, nil
	}
	_, user, err := m.repo.GetWithUser(ctx, s.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return user, nil
}

// Revoke 作废一条会话
func (m *Manager) Revoke(ctx context.Context, sessionID, reason string) error {
	return m.repo.Revoke(ctx, sessionID, m.now(), reason)
}

// RevokeUser 作废这个用户的全部会话（停用账号、换了口令），返回作废了几条。没做成自己再试几次；
// 返回错误 = 以前的登录可能还能用，调用方⛔ 不能当成做好了
func (m *Manager) RevokeUser(ctx context.Context, userID int64, reason string) (int64, error) {
	return insist(ctx, func() (int64, error) { return m.repo.RevokeUser(ctx, userID, m.now(), reason) })
}

// RevokeOthers 作废这个用户除 keepID 之外的会话（本人退出别处的登录，留下手里这一条）；没做成时同 RevokeUser
func (m *Manager) RevokeOthers(ctx context.Context, userID int64, keepID, reason string) (int64, error) {
	return insist(ctx, func() (int64, error) { return m.repo.RevokeOthers(ctx, userID, keepID, m.now(), reason) })
}

// revokeWaits 作废会话没做成之后，隔多久再试；试完还不成就报错
var revokeWaits = []time.Duration{100 * time.Millisecond, 400 * time.Millisecond}

func insist(ctx context.Context, revoke func() (int64, error)) (int64, error) {
	n, err := revoke()
	for _, wait := range revokeWaits {
		if err == nil {
			return n, nil
		}
		select {
		case <-ctx.Done():
			return n, err
		case <-time.After(wait):
			n, err = revoke()
		}
	}
	return n, err
}

// RevokeCreatedBefore 作废所有人建立得早于 before 的会话，返回作废了几条
func (m *Manager) RevokeCreatedBefore(ctx context.Context, before time.Time, reason string) (int64, error) {
	return m.repo.RevokeCreatedBefore(ctx, before, m.now(), reason)
}

// ConfirmedRecently 认证时刻是 at 的登录，算不算「刚确认过是本人」；零值（不知道什么时候认证的）不算
func (m *Manager) ConfirmedRecently(at time.Time) bool {
	age := m.now().Sub(at)
	return !at.IsZero() && age <= RecentWindow && age >= -clockSkew
}

// VerifyAccessToken 访问令牌 → 当前的登录：验签与到期之后按会话编号读一次库（会话与用户联表、按主键），
// 会话作废或到期、账号停用都不认
func (m *Manager) VerifyAccessToken(ctx context.Context, raw string) (*Login, error) {
	claims, err := m.parseAccess(raw)
	if err != nil {
		return nil, err
	}
	s, user, err := m.repo.GetWithUser(ctx, claims.SessionID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	now := m.now()
	if s == nil || s.UserID != claims.UserID || s.RevokedAt != nil || !now.Before(s.ExpiresAt) || !now.Before(s.IdleExpiresAt) {
		return nil, ErrSessionEnded
	}
	if !activePerson(user) {
		return nil, ErrUserInactive
	}
	return &Login{User: user, SessionID: s.ID, AuthenticatedAt: authenticatedAt(s)}, nil
}

// authenticatedAt 这次登录是什么时候认证的；升级前的不知道，为零值
func authenticatedAt(s *database.AuthSession) time.Time {
	if s.AuthenticatedAt == nil {
		return time.Time{}
	}
	return *s.AuthenticatedAt
}

// tokens 按会话当前的界限签访问令牌、定 Cookie 的到期
func (m *Manager) tokens(s *database.AuthSession, user *database.User, refresh string, now time.Time) (*Tokens, error) {
	ends := earlier(s.IdleExpiresAt, s.ExpiresAt)
	accessExpires := earlier(now.Add(m.cfg.AccessTTL), ends)
	access, err := m.signAccess(user.ID, s.ID, now, accessExpires)
	if err != nil {
		return nil, fmt.Errorf("签访问令牌: %w", err)
	}
	return &Tokens{SessionID: s.ID, AccessToken: access, AccessTTL: accessExpires.Sub(now), RefreshToken: refresh, RefreshExpiresAt: ends, User: user}, nil
}

// activePerson 启用中的人的账号（服务账号只凭访问令牌走对外入口，不是网页的登录主体）
func activePerson(u *database.User) bool {
	return u != nil && u.Status == database.UserStatusActive && u.IsPerson()
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
