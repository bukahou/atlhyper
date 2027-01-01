package sqlitefile

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database/sqlite/sqliteconn"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
)

// 这个测试程序带上 helperRoleEnv 重跑自己时，扮演另一个进程：SQLite 的文件锁按进程算，同一个进程里验不出来
const (
	helperRoleEnv = "SQLITEFILE_TEST_ROLE"
	helperDirEnv  = "SQLITEFILE_TEST_DIR"
)

func TestMain(m *testing.M) {
	switch os.Getenv(helperRoleEnv) {
	case "":
		os.Exit(m.Run())
	case "writer":
		runWriter(os.Getenv(helperDirEnv))
	case "holder":
		runHolder(os.Getenv(helperDirEnv))
	}
}

func mainPath(dir string) string    { return filepath.Join(dir, "master.db") }
func journalPath(dir string) string { return filepath.Join(dir, "incident-journal.db") }

// newPair 在新目录里造一对库：主库带表结构版本，两个库各有一行计数。计数按主控写复发的顺序走：
// 先在日志库记第 n 次，再写进主库。所以任何一刻都是「日志库 = 主库，或多 1」
func newPair(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	main := sqlitetest.OpenAt(t, mainPath(dir)).Conn
	journal := openShared(t, journalPath(dir))
	for _, db := range []*sql.DB{main, journal} {
		mustExec(t, db, `CREATE TABLE progress (id INTEGER PRIMARY KEY, seq INTEGER NOT NULL)`)
		mustExec(t, db, `INSERT INTO progress (id, seq) VALUES (1, 0)`)
	}
	mustExec(t, main, `CREATE TABLE filler (id INTEGER PRIMARY KEY, seq INTEGER NOT NULL, body BLOB NOT NULL)`)
	for i := range 200 {
		mustExec(t, main, `INSERT INTO filler (seq, body) VALUES (0, randomblob(?))`, 2000+i)
	}
	return dir
}

func openShared(t testing.TB, path string) *sql.DB {
	t.Helper()
	db, err := sqliteconn.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func mustExec(t testing.TB, db *sql.DB, statement string, args ...any) {
	t.Helper()
	if _, err := db.Exec(statement, args...); err != nil {
		t.Fatalf("%s：%v", statement, err)
	}
}

// runWriter 另一个进程，按主控的方式打开两个库，不停地写，直到被停掉
func runWriter(dir string) {
	main, err := sqliteconn.OpenFile(mainPath(dir))
	exitIf(err)
	journal, err := sqliteconn.OpenFile(journalPath(dir))
	exitIf(err)
	ctx := context.Background()
	fmt.Println("ready")
	for seq := 1; ; seq++ {
		_, err := journal.ExecContext(ctx, `UPDATE progress SET seq = ? WHERE id = 1`, seq)
		exitIf(err)
		tx, err := main.BeginTx(ctx, nil)
		exitIf(err)
		_, err = tx.Exec(`UPDATE progress SET seq = ? WHERE id = 1`, seq)
		exitIf(err)
		// 同一个事务里改散在各页的行：副本缺页或混了两次提交时，这些行的 seq 会不一样
		_, err = tx.Exec(`UPDATE filler SET seq = ?, body = randomblob(length(body)) WHERE id % 10 = 0`, seq)
		exitIf(err)
		exitIf(tx.Commit())
	}
}

// runHolder 另一个进程，按主控的方式打开主库，什么都不做，直到标准输入关掉
func runHolder(dir string) {
	db, err := sqliteconn.OpenFile(mainPath(dir))
	exitIf(err)
	fmt.Println("ready")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	exitIf(db.Close())
}

func exitIf(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "辅助进程：", err)
		os.Exit(1)
	}
}

// startHelper 起一个辅助进程，等它把库打开；返回停掉它的函数（测试结束时没停的也会停）
func startHelper(t testing.TB, role, dir string) (cmd *exec.Cmd, stop func()) {
	t.Helper()
	cmd = exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), helperRoleEnv+"="+role, helperDirEnv+"="+dir)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		_ = stdin.Close()
		if role == "writer" {
			_ = cmd.Process.Kill()
		}
		var exit *exec.ExitError
		if err := cmd.Wait(); err != nil && (role != "writer" || !errors.As(err, &exit) || exit.Exited()) {
			t.Errorf("辅助进程 %s 自己退出了：%v", role, err)
		}
	}
	t.Cleanup(stop)
	ready := make(chan error, 1)
	go func() {
		_, err := bufio.NewReader(stdout).ReadString('\n')
		ready <- err
	}()
	select {
	case err := <-ready:
		if err != nil {
			t.Fatalf("辅助进程 %s 没起来：%v", role, err)
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("辅助进程 %s 30 秒没起来", role)
	}
	return cmd, stop
}
