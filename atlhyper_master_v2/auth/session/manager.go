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
	if err := m.repo.Create(ctx, s, refresh.Hash); err != nil {
		return nil, fmt.Errorf("建会话: %w", err)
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
		case s.RevokedAt != nil || !now.Before(s.ExpiresAt) || !now.Before(s.IdleExpiresAt):
			refused = ErrSessionEnded
			return database.RefreshDecision{}
		case !activePerson(use.User):
			refused = ErrUserInactive
			return database.RefreshDecision{Revoke: database.SessionRevokeUserInactive, Now: now}
		case !use.FirstUse && use.Token.UsedAt != nil && now.Sub(*use.Token.UsedAt) > ReuseGrace:
			refused = ErrTokenReused
			return database.RefreshDecision{Revoke: database.SessionRevokeReuse, Now: now}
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
		return nil, &Refused{Err: refused, User: use.User}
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

// RevokeUser 作废这个用户的全部会话（停用账号；以后有改密码时同样调它），返回作废了几条
func (m *Manager) RevokeUser(ctx context.Context, userID int64, reason string) (int64, error) {
	return m.repo.RevokeUser(ctx, userID, m.now(), reason)
}

// VerifyAccessToken 访问令牌 → 当前的用户：验签与到期之后按会话编号读一次库（会话与用户联表、按主键），
// 会话作废或到期、账号停用都不认
func (m *Manager) VerifyAccessToken(ctx context.Context, raw string) (*database.User, error) {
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
	return user, nil
}

// tokens 按会话当前的界限签访问令牌、定 Cookie 的到期
func (m *Manager) tokens(s *database.AuthSession, user *database.User, refresh string, now time.Time) (*Tokens, error) {
	ends := earlier(s.IdleExpiresAt, s.ExpiresAt)
	accessExpires := earlier(now.Add(m.cfg.AccessTTL), ends)
	access, err := m.signAccess(user.ID, s.ID, now, accessExpires)
	if err != nil {
		return nil, fmt.Errorf("签访问令牌: %w", err)
	}
	return &Tokens{AccessToken: access, AccessTTL: accessExpires.Sub(now), RefreshToken: refresh, RefreshExpiresAt: ends, User: user}, nil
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
