package sqliteconn

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// 写锁正被别人占着：说明写得进，不算写不进；等到一半 ctx 到点也一样
func TestCheckWritable_LockedByAnother(t *testing.T) {
	path := filepath.Join(t.TempDir(), "busy.db")
	holder, err := OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	conn, err := holder.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(t.Context(), `BEGIN IMMEDIATE`); err != nil {
		t.Fatal(err)
	}
	waiter, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(300)")
	if err != nil {
		t.Fatal(err)
	}
	defer waiter.Close()
	if _, err := waiter.ExecContext(t.Context(), `BEGIN IMMEDIATE`); !IsLockTimeout(err) {
		t.Fatalf("锁没占住：%v", err)
	}
	for name, limit := range map[string]time.Duration{"等到放弃": time.Minute, "ctx 到点": 20 * time.Millisecond} {
		ctx, cancel := context.WithTimeout(t.Context(), limit)
		if err := CheckWritable(ctx, waiter, path); err != nil {
			t.Errorf("%s：%v", name, err)
		}
		cancel()
	}
}
