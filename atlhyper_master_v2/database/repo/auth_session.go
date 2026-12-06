// atlhyper_master_v2/database/repo/auth_session.go
// AuthSessionRepository 实现（网页登录的会话与刷新令牌）
package repo

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type authSessionRepo struct {
	db      *sql.DB
	dialect database.AuthSessionDialect
}

func newAuthSessionRepo(db *sql.DB, dialect database.AuthSessionDialect) *authSessionRepo {
	return &authSessionRepo{db: db, dialect: dialect}
}

func (r *authSessionRepo) Create(ctx context.Context, s *database.AuthSession, firstTokenHash string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // 提交后为空操作

	query, args := r.dialect.InsertSession(s)
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return err
	}
	query, args = r.dialect.InsertToken(database.AuthRefreshToken{Hash: firstTokenHash, SessionID: s.ID, IssuedAt: s.CreatedAt})
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return err
	}
	return tx.Commit()
}

// UseRefreshToken 事务的第一条语句是写（记下已用），先拿到写锁再读：
// WAL 下先读后写的事务在别的连接写过之后升级会直接失败（不等 busy_timeout）
func (r *authSessionRepo) UseRefreshToken(ctx context.Context, tokenHash string, now time.Time, decide func(*database.RefreshTokenUse) database.RefreshDecision) (*database.RefreshTokenUse, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	query, args := r.dialect.MarkTokenUsed(tokenHash, now)
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	marked, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	query, args = r.dialect.SelectTokenUse(tokenHash)
	use, err := r.dialect.ScanTokenUse(tx.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	use.FirstUse = marked == 1

	decision := decide(use)
	if decision.Revoke != "" {
		query, args = r.dialect.RevokeSession(use.Session.ID, decision.Now, decision.Revoke)
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return nil, err
		}
		return use, tx.Commit()
	}
	if !decision.Rotate {
		return use, nil // 拒绝且不作废：回滚，什么都不改
	}
	query, args = r.dialect.InsertToken(database.AuthRefreshToken{Hash: decision.NextHash, SessionID: use.Session.ID, ParentHash: tokenHash, IssuedAt: decision.Now})
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return nil, err
	}
	query, args = r.dialect.TouchSession(use.Session.ID, decision.Now, decision.IdleExpiresAt)
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return nil, err
	}
	return use, tx.Commit()
}

func (r *authSessionRepo) GetWithUser(ctx context.Context, sessionID string) (*database.AuthSession, *database.User, error) {
	if sessionID == "" {
		return nil, nil, nil
	}
	query, args := r.dialect.SelectSessionWithUser(sessionID)
	s, u, err := r.dialect.ScanSessionWithUser(r.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	}
	return s, u, err
}

func (r *authSessionRepo) RevokeByTokenHash(ctx context.Context, tokenHash string, at time.Time, reason string) (*database.AuthSession, bool, error) {
	query, args := r.dialect.SelectSessionByTokenHash(tokenHash)
	s, err := r.dialect.ScanSession(r.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if s.RevokedAt != nil {
		return s, false, nil
	}
	query, args = r.dialect.RevokeSession(s.ID, at, reason)
	if _, err := r.db.ExecContext(ctx, query, args...); err != nil {
		return nil, false, err
	}
	s.RevokedAt, s.RevokeReason = &at, reason
	return s, true, nil
}

func (r *authSessionRepo) RevokeUser(ctx context.Context, userID int64, at time.Time, reason string) (int64, error) {
	query, args := r.dialect.RevokeUser(userID, at, reason)
	res, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *authSessionRepo) DeleteEndedBefore(ctx context.Context, before time.Time) (int64, error) {
	query, args := r.dialect.DeleteEndedBefore(before)
	res, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

var _ database.AuthSessionRepository = (*authSessionRepo)(nil)
