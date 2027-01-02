package sqlitetest

import (
	"context"
	"database/sql"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// heldBusyTimeout 占着写锁期间被测连接的忙等超时（短一些，测试不用等主库默认的 5 秒）
const heldBusyTimeout = 20 * time.Millisecond

// HoldWriteLock 另开一个连接占住 conn 那个库文件的写锁（BEGIN IMMEDIATE），模拟存储卡住：
// 这期间 conn 上的写入等忙等超时后得到驱动的 SQLITE_BUSY（真实的锁冲突，不是模拟的文字）。
// conn 的连接池临时收成一条、忙等超时改短，解除时恢复。返回解除的函数；测试结束时没解除的也会解除
func HoldWriteLock(t testing.TB, conn *sql.DB) (release func()) {
	t.Helper()
	OnlySQLite(t, conn)
	ctx := context.Background()
	var seq int
	var name, path string
	if err := conn.QueryRowContext(ctx, `PRAGMA database_list`).Scan(&seq, &name, &path); err != nil {
		t.Fatalf("读库文件路径：%v", err)
	}
	conn.SetMaxOpenConns(1)
	if _, err := conn.ExecContext(ctx, `PRAGMA busy_timeout = `+itoa(heldBusyTimeout.Milliseconds())); err != nil {
		t.Fatal(err)
	}

	holder, err := sql.Open("sqlite", filepath.Clean(path)+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	locked, err := holder.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := locked.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		t.Fatalf("占写锁：%v", err)
	}
	released := false
	release = func() {
		if released {
			return
		}
		released = true
		if _, err := locked.ExecContext(ctx, `ROLLBACK`); err != nil {
			t.Errorf("放开写锁：%v", err)
		}
		_ = locked.Close()
		_ = holder.Close()
		if _, err := conn.ExecContext(ctx, `PRAGMA busy_timeout = 5000`); err != nil {
			t.Errorf("恢复忙等超时：%v", err)
		}
		conn.SetMaxOpenConns(0)
	}
	t.Cleanup(release)
	return release
}

// BusyError 造一次真实的锁冲突，返回驱动给的错误（结果码 SQLITE_BUSY）：给用假仓库模拟「存储卡住」的测试用
func BusyError(t testing.TB) error {
	t.Helper()
	conn, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "busy.db")+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Exec(`CREATE TABLE t (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	release := HoldWriteLock(t, conn)
	defer release()
	_, busy := conn.Exec(`INSERT INTO t (id) VALUES (1)`)
	if busy == nil {
		t.Fatal("占着写锁时写入应失败")
	}
	return busy
}

func itoa(n int64) string {
	return strconv.FormatInt(n, 10)
}
