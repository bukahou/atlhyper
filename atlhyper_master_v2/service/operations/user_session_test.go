package operations

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/auth/session"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
)

// 停用账号：这个用户的全部网页登录立刻作废（重新启用也不复活）；只改角色、显示名不动登录
func TestUpdateUser_DisableRevokesAllSessions(t *testing.T) {
	db, err := database.NewDatabase(database.Config{Type: "sqlite", Path: filepath.Join(t.TempDir(), "master.db")}, sqlite.NewDialect())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Conn.Close() })
	repo.Init(db, sqlite.NewDialect())
	ctx := context.Background()
	mgr := session.NewSessionManager(session.Config{Secret: "operations-test-secret-placeholder", AccessTTL: 15 * time.Minute, IdleTimeout: time.Hour, MaxLifetime: 24 * time.Hour}, db.AuthSessions)
	users := NewUserService(db.User, db.UserIdentity, mgr)

	u := &database.User{Username: "bob", PasswordHash: "placeholder-not-a-real-hash", Role: 1, Status: 1}
	if err := users.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	a, _ := mgr.Start(ctx, u, database.AuthMethodPassword)
	b, _ := mgr.Start(ctx, u, database.AuthMethodOIDC)

	u.Role = 2
	if err := users.UpdateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.VerifyAccessToken(ctx, a.AccessToken); err != nil {
		t.Errorf("只改角色不动登录：%v", err)
	}

	u.Status = 0
	if err := users.UpdateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	u.Status = 1
	if err := users.UpdateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	for _, tok := range []*session.Tokens{a, b} {
		if _, err := mgr.VerifyAccessToken(ctx, tok.AccessToken); !errors.Is(err, session.ErrSessionEnded) {
			t.Errorf("停用过的账号，原来的登录都作废：%v", err)
		}
		if _, err := mgr.Refresh(ctx, tok.RefreshToken); !errors.Is(err, session.ErrSessionEnded) {
			t.Errorf("刷新令牌也作废：%v", err)
		}
	}
}
