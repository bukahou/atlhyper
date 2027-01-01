package backup

import (
	"bufio"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqliteconn"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitefile"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master/store/recurjournal"
)

// 这个测试程序带上 roleEnv 重跑自己时，扮演另一个进程（文件锁、被强行杀掉、写入上限都按进程算）
const (
	roleEnv     = "BACKUP_TEST_ROLE"
	databaseEnv = "BACKUP_TEST_DATABASE"
	dirEnv      = "BACKUP_TEST_DIR"
	numberEnv   = "BACKUP_TEST_NUMBER"
)

func TestMain(m *testing.M) {
	role := os.Getenv(roleEnv)
	if role == "" {
		os.Exit(m.Run())
	}
	number, _ := strconv.Atoi(os.Getenv(numberEnv))
	os.Exit(playRole(role, os.Getenv(databaseEnv), os.Getenv(dirEnv), number))
}

func playRole(role, databasePath, dir string, number int) int {
	program, err := CurrentProgram()
	if err != nil {
		return reportHelper(err)
	}
	switch role {
	case "hold": // 像主控那样开着库，直到标准输入关掉
		db, err := sqliteconn.OpenFile(databasePath)
		if err != nil {
			return reportHelper(err)
		}
		fmt.Println("ready")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		return reportHelper(db.Close())
	case "take":
		_, err = Take(context.Background(), TakeRequest{DatabasePath: databasePath, TargetDir: dir, Program: program})
	case "take-limited": // 这个进程写任何文件都不能超过 number 字节
		signal.Ignore(syscall.SIGXFSZ)
		limit := syscall.Rlimit{Cur: uint64(number), Max: uint64(number)}
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
			return reportHelper(err)
		}
		_, err = Take(context.Background(), TakeRequest{DatabasePath: databasePath, TargetDir: dir, Program: program})
	case "restore-killed": // 第 number 次改名之前把自己强行杀掉
		r := realRestorer()
		r.rename = func(oldPath, newPath string) error {
			if number--; number == 0 {
				_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
				select {}
			}
			return os.Rename(oldPath, newPath)
		}
		_, err = r.restore(context.Background(), RestoreRequest{DatabasePath: databasePath, BackupDir: dir, Program: program})
	}
	return reportHelper(err)
}

func reportHelper(err error) int {
	if err == nil {
		return 0
	}
	code := CodeFailed
	var problem *Problem
	if errors.As(err, &problem) {
		code = problem.Code
	}
	fmt.Printf("%s %v\n", code, err)
	return 1
}

func helperCommand(role, databasePath, dir string, number int) *exec.Cmd {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), roleEnv+"="+role, databaseEnv+"="+databasePath, dirEnv+"="+dir, numberEnv+"="+strconv.Itoa(number))
	return cmd
}

// holdOpen 另一个进程开着这个库；返回让它关掉的函数
func holdOpen(t *testing.T, databasePath string) (pid int, release func()) {
	t.Helper()
	cmd := helperCommand("hold", databasePath, "", 0)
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
	released := false
	release = func() {
		if released {
			return
		}
		released = true
		_ = stdin.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("开着库的进程：%v", err)
		}
	}
	t.Cleanup(release)
	if _, err := bufio.NewReader(stdout).ReadString('\n'); err != nil {
		t.Fatalf("开着库的进程没起来：%v", err)
	}
	return cmd.Process.Pid, release
}

func realRestorer() restorer {
	return restorer{now: time.Now, freeBytes: freeBytes, heldByOther: sqlitefile.HeldByOther, rename: os.Rename}
}

func currentProgram(t testing.TB) Program {
	t.Helper()
	program, err := CurrentProgram()
	if err != nil {
		t.Fatal(err)
	}
	return program
}

// newDataDir 主控停下之后的数据目录：迁移好的主库与复发日志库，各有一行 marker。返回主库的路径
func newDataDir(t testing.TB, marker string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data", "main.db")
	if err := os.Mkdir(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := sqlitetest.OpenAt(t, path).Conn.Close(); err != nil {
		t.Fatal(err)
	}
	writeMarker(t, path, marker)
	return path
}

// writeMarker 在两个库里各改成 marker；写完就关掉（最后一个连接关掉时 -wal 并回主文件）
func writeMarker(t testing.TB, databasePath, marker string) {
	t.Helper()
	db := openDatabase(t, databasePath)
	if _, err := db.Exec(`INSERT INTO settings (key, value, updated_at) VALUES ('test.marker', ?, '2026-12-01T00:00:00Z')
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, marker); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	journal, err := recurjournal.OpenRecurrenceJournal(recurjournal.PathBeside(databasePath))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if err := errors.Join(
		journal.RecordPending(context.Background(), database.PendingRecurrence{IncidentID: marker, RecurredAt: at, JournaledAt: at}),
		journal.Close()); err != nil {
		t.Fatal(err)
	}
}

func openDatabase(t testing.TB, path string) *sql.DB {
	t.Helper()
	db, err := sqliteconn.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

// readMarker 主库与复发日志库里现在的 marker（日志库取最后记的那条；没有日志库时为空）
func readMarker(t testing.TB, databasePath string) (main, journal string) {
	t.Helper()
	db := openDatabase(t, databasePath)
	defer db.Close()
	if err := db.QueryRow(`SELECT value FROM settings WHERE key = 'test.marker'`).Scan(&main); err != nil {
		t.Fatalf("读主库：%v", err)
	}
	path := recurjournal.PathBeside(databasePath)
	if found, err := exists(path); err != nil || !found {
		return main, ""
	}
	beside := openDatabase(t, path)
	defer beside.Close()
	if err := beside.QueryRow(`SELECT incident_id FROM pending_recurrences ORDER BY rowid DESC LIMIT 1`).Scan(&journal); err != nil {
		t.Fatalf("读复发日志库：%v", err)
	}
	return main, journal
}

// takeBackup 做一份备份，返回它的目录
func takeBackup(t testing.TB, databasePath string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "backups", "b1")
	if _, err := Take(context.Background(), TakeRequest{DatabasePath: databasePath, TargetDir: dir, Program: currentProgram(t)}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// snapshotTree 目录里每个文件的路径、权限与内容（比较「和原来一样」用）
func snapshotTree(t testing.TB, root string) map[string]string {
	t.Helper()
	tree := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		tree[name] = info.Mode().String()
		if !entry.IsDir() {
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			tree[name] += fmt.Sprintf(" %x", sha256.Sum256(content))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func requireSameTree(t testing.TB, when, root string, want map[string]string) {
	t.Helper()
	got := snapshotTree(t, root)
	for name, state := range want {
		if got[name] != state {
			t.Errorf("%s：%s 变了：%q → %q", when, name, state, got[name])
		}
	}
	for name := range got {
		if _, known := want[name]; !known {
			t.Errorf("%s：多了 %s", when, name)
		}
	}
}

func requireProblem(t testing.TB, when string, err error, code Code, data DataState) *Problem {
	t.Helper()
	var problem *Problem
	if !errors.As(err, &problem) {
		t.Fatalf("%s：err = %v，want %s", when, err, code)
	}
	if problem.Code != code || problem.Data != data {
		t.Errorf("%s：%s / %q（%v），want %s / %q", when, problem.Code, problem.Data, problem, code, data)
	}
	return problem
}

func directoryNames(t testing.TB, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}
