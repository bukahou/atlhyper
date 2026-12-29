package repo_test

import (
	"context"
	"slices"
	"testing"
	"time"
)

// 「先不管」记在账号上：按人、按集群分开，再说一次不出错；账号删掉时一起删掉
func TestEnvironmentDismissal(t *testing.T) {
	db := openNotifyTestDB(t)
	ctx := context.Background()
	for _, id := range []int{1, 2} {
		if _, err := db.Conn.ExecContext(ctx, `INSERT INTO users (id, kind, password_hash, email, created_at, updated_at) VALUES (?, 'social', '', ?, '', '')`,
			id, []string{"", "alice@example.com", "bob@example.com"}[id]); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for _, s := range []struct {
		user    int64
		cluster string
		items   []string
	}{{1, "c1", []string{"traces", "logs"}}, {1, "c1", []string{"logs"}}, {1, "c2", []string{"ingress_requests"}}, {2, "c1", []string{"container_usage"}}} {
		if err := db.EnvironmentDismissal.Save(ctx, s.user, s.cluster, s.items, at); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := db.EnvironmentDismissal.List(ctx, 1, "c1"); err != nil || !slices.Equal(got, []string{"logs", "traces"}) {
		t.Errorf("%v %v", got, err)
	}
	if _, err := db.Conn.ExecContext(ctx, `DELETE FROM users WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	gone, _ := db.EnvironmentDismissal.List(ctx, 1, "c1")
	kept, _ := db.EnvironmentDismissal.List(ctx, 2, "c1")
	if len(gone) != 0 || len(kept) != 1 {
		t.Errorf("删了账号：%v，别人的 %v", gone, kept)
	}
}
