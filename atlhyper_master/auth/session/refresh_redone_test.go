package session

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// redone 换令牌的事务被数据库退回、从头再做：decide 先看到 before 改过的，再看到真的
type redone struct {
	database.AuthSessionRepository
	before func(*database.RefreshTokenUse)
}

func (r redone) UseRefreshToken(ctx context.Context, hash string, now time.Time, decide func(*database.RefreshTokenUse) database.RefreshDecision) (*database.RefreshTokenUse, error) {
	return r.AuthSessionRepository.UseRefreshToken(ctx, hash, now, func(use *database.RefreshTokenUse) database.RefreshDecision {
		earlier := *use
		r.before(&earlier)
		decide(&earlier)
		return decide(use)
	})
}

// 第一次判成不让进、退回重做时判成让进：算后一次的，不带着前一次的理由把他挡在外面
func TestRefresh_RedoneTransactionForgetsFirstAnswer(t *testing.T) {
	m, _, _, u := newTestManager(t)
	first := mustStart(t, m, u)
	m.repo = redone{m.repo, func(use *database.RefreshTokenUse) { use.Session.RevokedAt = &use.Session.CreatedAt }}
	if _, err := m.Refresh(context.Background(), first.RefreshToken); err != nil {
		t.Errorf("重做那一次是让进的，得到 %v", err)
	}
}
