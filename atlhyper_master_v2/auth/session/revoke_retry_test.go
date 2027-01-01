package session

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// busyRepo 作废会话的头几次写不进去
type busyRepo struct {
	database.AuthSessionRepository
	failures, calls int
}

func (b *busyRepo) attempt() error {
	b.calls++
	if b.calls <= b.failures {
		return errors.New("database is locked")
	}
	return nil
}

func (b *busyRepo) RevokeUser(context.Context, int64, time.Time, string) (int64, error) {
	return 3, b.attempt()
}

func (b *busyRepo) RevokeOthers(context.Context, int64, string, time.Time, string) (int64, error) {
	return 2, b.attempt()
}

// 作废会话没做成再试几次：试一次就算了的话，别人手里的登录就一直能用。一直不成时照实报；请求取消了不再等
func TestRevoke_TriesAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		for name, revoke := range map[string]func(*Manager, context.Context) (int64, error){
			"全部": func(m *Manager, ctx context.Context) (int64, error) { return m.RevokeUser(ctx, 1, "test") },
			"别处": func(m *Manager, ctx context.Context) (int64, error) { return m.RevokeOthers(ctx, 1, "keep", "test") },
		} {
			want := map[string]int64{"全部": 3, "别处": 2}[name]
			repo := &busyRepo{failures: 2}
			if n, err := revoke(&Manager{repo: repo, now: time.Now}, ctx); err != nil || n != want || repo.calls != 3 {
				t.Errorf("%s：第三次成了 = %d %v，试了 %d 次", name, n, err, repo.calls)
			}
			repo = &busyRepo{failures: 100}
			if _, err := revoke(&Manager{repo: repo, now: time.Now}, ctx); err == nil || repo.calls != 3 {
				t.Errorf("%s：一直不成 = %v，试了 %d 次", name, err, repo.calls)
			}
			gone, cancel := context.WithCancel(ctx)
			cancel()
			repo = &busyRepo{failures: 100}
			if _, err := revoke(&Manager{repo: repo, now: time.Now}, gone); err == nil || repo.calls != 1 {
				t.Errorf("%s：已经取消 = %v，试了 %d 次", name, err, repo.calls)
			}
		}
	})
}
