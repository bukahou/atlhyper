package sqlitefile

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type pairProgress struct{ main, journal int }

// copyPair 复制一对库到新目录
func copyPair(t testing.TB, c copier, dir string) (string, error) {
	t.Helper()
	out := t.TempDir()
	_, err := c.copy(context.Background(), CopyPlan{Source: mainPath(dir), Target: mainPath(out)},
		[]CopyPlan{{Source: journalPath(dir), Target: journalPath(out)}})
	return out, err
}

// readCopiedPair 核对两份副本完好，读出各自的计数；主库副本里同一个事务写的行须是同一个数
func readCopiedPair(t testing.TB, out string) pairProgress {
	t.Helper()
	if _, err := InspectStandalone(context.Background(), mainPath(out)); err != nil {
		t.Fatalf("主库的副本：%v", err)
	}
	main, journal := openCopy(t, mainPath(out)), openCopy(t, journalPath(out))
	defer main.Close()
	defer journal.Close()
	if err := checkIntegrity(context.Background(), journal); err != nil {
		t.Fatalf("日志库的副本：%v", err)
	}
	var got pairProgress
	var lowest, highest int
	if err := main.QueryRow(`SELECT seq, (SELECT min(seq) FROM filler WHERE id % 10 = 0), (SELECT max(seq) FROM filler WHERE id % 10 = 0)
		FROM progress`).Scan(&got.main, &lowest, &highest); err != nil {
		t.Fatal(err)
	}
	if lowest != got.main || highest != got.main {
		t.Fatalf("主库的副本混了几次提交：计数 %d，同一个事务写的行在 %d 到 %d", got.main, lowest, highest)
	}
	if err := journal.QueryRow(`SELECT seq FROM progress`).Scan(&got.journal); err != nil {
		t.Fatal(err)
	}
	return got
}

func openCopy(t testing.TB, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", fileURI(path, url.Values{"mode": {"ro"}, "immutable": {"1"}}))
	if err != nil {
		t.Fatal(err)
	}
	return db
}

// 另一个进程不停地写，同时复制 40 次：每次两份副本都完好，而且是同一时刻的（日志库 = 主库，或多 1）
func TestCopyAtSameInstant_WhileAnotherProcessWrites(t *testing.T) {
	dir := newPair(t)
	startHelper(t, "writer", dir)
	seen := map[int]bool{}
	for i := range 40 {
		out, err := copyPair(t, copier{now: time.Now}, dir)
		if err != nil {
			t.Fatalf("第 %d 次：%v", i, err)
		}
		got := readCopiedPair(t, out)
		if got.journal != got.main && got.journal != got.main+1 {
			t.Fatalf("第 %d 次：两个库不是同一时刻的：主库 %d，日志库 %d", i, got.main, got.journal)
		}
		seen[got.main] = true
		_ = os.RemoveAll(out)
	}
	if len(seen) < 20 {
		t.Fatalf("写的进程没怎么动：40 次只见到 %d 个不同的计数，这个测试没有测到边写边复制", len(seen))
	}
}

// 主库的快照开了、日志库的还没开时，日志库写不进：两个快照之间没有空当
func TestCopyAtSameInstant_JournalHeldBetweenSnapshots(t *testing.T) {
	dir := newPair(t)
	main, journal := openShared(t, mainPath(dir)), openShared(t, journalPath(dir))
	written := make(chan error, 1)
	c := copier{now: time.Now, afterMainSnapshot: func() {
		// 主库照样写得进（不占它的写锁），这次写入不在快照里
		mustExec(t, main, `UPDATE progress SET seq = 1`)
		go func() {
			_, err := journal.Exec(`UPDATE progress SET seq = 2`)
			written <- err
		}()
		select {
		case <-written:
			t.Error("两个快照之间日志库被改了")
		case <-time.After(100 * time.Millisecond):
		}
	}}
	out, err := copyPair(t, c, dir)
	if err != nil {
		t.Fatal(err)
	}
	db := openCopy(t, journalPath(out))
	defer db.Close()
	mainCopy := openCopy(t, mainPath(out))
	defer mainCopy.Close()
	var mainSeq, journalSeq int
	if err := errors.Join(mainCopy.QueryRow(`SELECT seq FROM progress`).Scan(&mainSeq), db.QueryRow(`SELECT seq FROM progress`).Scan(&journalSeq)); err != nil {
		t.Fatal(err)
	}
	if mainSeq != 0 || journalSeq != 0 {
		t.Errorf("副本应都停在主库快照那一刻（0、0），实际 主库 %d、日志库 %d", mainSeq, journalSeq)
	}
	select { // 占锁只在开快照那一下：之后照常写得进
	case err := <-written:
		if err != nil {
			t.Errorf("等着的那次写入应在放开后写成：%v", err)
		}
	case <-time.After(10 * time.Second):
		t.Error("日志库的写锁没有放开")
	}
}

// 副本是单独一个文件、权限 0600；源库的内容不变；路径里有 ?、#、% 时不会被当成参数
func TestCopyAtSameInstant_StandaloneFiles(t *testing.T) {
	dir := newPair(t)
	out := filepath.Join(t.TempDir(), "a?b#c%20d")
	if err := os.Mkdir(out, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := CopyAtSameInstant(context.Background(), CopyPlan{Source: mainPath(dir), Target: mainPath(out)},
		CopyPlan{Source: journalPath(dir), Target: journalPath(out)}); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, fmt.Sprintf("%s %o", entry.Name(), info.Mode().Perm()))
	}
	if want := "[incident-journal.db 600 master.db 600]"; fmt.Sprint(names) != want {
		t.Errorf("副本目录里是 %v，want %s", names, want)
	}

	// 别的工具（如 sqlite3 命令行）在只读的目录里也打得开：副本还写着 WAL 模式的话，打开要在旁边建 -shm，会失败
	if err := os.Chmod(out, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(out, 0o700)
	db, err := sql.Open("sqlite", fileURI(mainPath(out), url.Values{"mode": {"ro"}}))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var seq int
	if err := db.QueryRow(`SELECT seq FROM progress`).Scan(&seq); err != nil {
		t.Errorf("只读目录里的副本打不开：%v", err)
	}
}

// 主控没开着、上次又没正常停（最后的写还在 -wal 里）：副本里要有那些写
func TestCopyAtSameInstant_AfterUncleanStop(t *testing.T) {
	dir := newPair(t)
	mustExec(t, openShared(t, mainPath(dir)), `UPDATE progress SET seq = 7`)
	crashed := t.TempDir()
	for _, name := range []string{"master.db", "master.db-wal", "incident-journal.db", "incident-journal.db-wal"} {
		content, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(crashed, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out, err := copyPair(t, copier{now: time.Now}, crashed)
	if err != nil {
		t.Fatal(err)
	}
	db := openCopy(t, mainPath(out))
	defer db.Close()
	var seq int
	if err := db.QueryRow(`SELECT seq FROM progress`).Scan(&seq); err != nil || seq != 7 {
		t.Errorf("副本里的计数 = %d（err=%v），want 7", seq, err)
	}
}

func TestCopyAtSameInstant_Refusals(t *testing.T) {
	dir := newPair(t)
	ctx := context.Background()

	t.Run("源库没有时报错，不新建", func(t *testing.T) {
		empty := t.TempDir()
		_, err := CopyAtSameInstant(ctx, CopyPlan{Source: mainPath(empty), Target: filepath.Join(t.TempDir(), "x")})
		if err == nil {
			t.Fatal("应报错")
		}
		if entries, _ := os.ReadDir(empty); len(entries) != 0 {
			t.Errorf("不该在源目录里建文件：%v", entries)
		}
	})
	t.Run("目标已有时报错，不覆盖", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "taken")
		if err := os.WriteFile(target, []byte("别的内容"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := CopyAtSameInstant(ctx, CopyPlan{Source: mainPath(dir), Target: target}); !errors.Is(err, fs.ErrExist) {
			t.Errorf("err = %v，want 已存在", err)
		}
		if content, _ := os.ReadFile(target); string(content) != "别的内容" {
			t.Error("原来的内容被改了")
		}
	})
	t.Run("取消时停下", func(t *testing.T) {
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := CopyAtSameInstant(cancelled, CopyPlan{Source: mainPath(dir), Target: filepath.Join(t.TempDir(), "x")}); !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v，want 已取消", err)
		}
	})
}

func TestSizeBytes(t *testing.T) {
	dir := newPair(t)
	out, err := copyPair(t, copier{now: time.Now}, dir)
	if err != nil {
		t.Fatal(err)
	}
	size, err := SizeBytes(context.Background(), mainPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(mainPath(out))
	if err != nil {
		t.Fatal(err)
	}
	if size != info.Size() {
		t.Errorf("SizeBytes = %d，副本实际 %d 字节", size, info.Size())
	}
}
