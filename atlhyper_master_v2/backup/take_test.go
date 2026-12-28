package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/atlhyper_master_v2/database/sqlite/recurjournal"
	"AtlHyper/atlhyper_master_v2/database/sqlite/sqlitefile"
)

// 主控开着时备份：目录、权限、说明都对，备份出来的库主控打得开、内容是备份那一刻的
func TestTake_WhileDatabaseOpen(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	holdOpen(t, databasePath)
	program := currentProgram(t)
	program.Version, program.Commit = "v9.9.9", "0123456789abcdef"
	target := filepath.Join(t.TempDir(), "上级还没有", "b1")
	before := time.Now().Add(-time.Second)

	taken, err := Take(context.Background(), TakeRequest{DatabasePath: databasePath, TargetDir: target, Program: program})
	if err != nil {
		t.Fatal(err)
	}
	writeMarker(t, databasePath, "checkout") // 之后的写不影响备份

	var modes []string
	for _, name := range []string{".", "incident-journal.db", ManifestName, "master.db"} {
		info, err := os.Stat(filepath.Join(target, name))
		if err != nil {
			t.Fatal(err)
		}
		modes = append(modes, fmt.Sprintf("%o", info.Mode().Perm()))
	}
	if got := strings.Join(modes, " "); got != "700 600 600 600" {
		t.Errorf("目录与文件的权限是 %s", got)
	}
	if names := directoryNames(t, target); len(names) != 3 {
		t.Errorf("备份里有 %v，want 两个库与一份说明", names)
	}
	if names := directoryNames(t, filepath.Dir(target)); len(names) != 1 {
		t.Errorf("上级目录里留下了别的：%v", names)
	}

	content, err := os.ReadFile(filepath.Join(target, ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	var written Manifest
	if err := json.Unmarshal(content, &written); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(written) != fmt.Sprint(taken.Manifest) {
		t.Errorf("返回的说明与写下的不一样：\n%+v\n%+v", taken.Manifest, written)
	}
	takenAt, err := time.Parse(time.RFC3339, written.TakenAt)
	if err != nil || takenAt.Before(before.Truncate(time.Second)) || takenAt.After(time.Now()) {
		t.Errorf("时刻 %s 不对（err=%v）", written.TakenAt, err)
	}
	if written.ProgramVersion != "v9.9.9" || written.ProgramCommit != "0123456789abcdef" {
		t.Errorf("程序版本 %s %s", written.ProgramVersion, written.ProgramCommit)
	}
	versions := map[Role]int64{}
	for _, file := range written.Files {
		versions[file.Role] = file.SchemaVersion
	}
	if fmt.Sprint(versions) != fmt.Sprint(program.SchemaVersions) {
		t.Errorf("表结构版本 %v，want %v", versions, program.SchemaVersions)
	}
	if _, err := Verify(context.Background(), target, program); err != nil {
		t.Errorf("刚做好的备份核对不过：%v", err)
	}

	// 主控照它自己的步骤（含迁移）打得开
	opened, err := database.NewDatabase(database.Config{Type: "sqlite", Path: filepath.Join(target, "master.db")}, sqlite.NewDialect())
	if err != nil {
		t.Fatal(err)
	}
	if err := opened.Conn.Close(); err != nil {
		t.Fatal(err)
	}
	if main, journal := readMarker(t, filepath.Join(target, "master.db")); main != "shop" || journal != "shop" {
		t.Errorf("备份的内容是 %s / %s，want 备份那一刻的 shop / shop", main, journal)
	}
}

// 没有复发日志库时只备主库，并在说明里看得出来
func TestTake_WithoutJournal(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	if err := os.Remove(recurjournal.PathBeside(databasePath)); err != nil {
		t.Fatal(err)
	}
	dir := takeBackup(t, databasePath)
	verified, err := Verify(context.Background(), dir, currentProgram(t))
	if err != nil || len(verified.Manifest.Files) != 1 || verified.Manifest.Files[0].Role != RoleMain {
		t.Errorf("清单 %+v（err=%v），want 只有主库", verified.Manifest.Files, err)
	}
	if _, err := os.Stat(recurjournal.PathBeside(databasePath)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("备份不该在数据目录里建复发日志库（err=%v）", err)
	}
}

func TestTake_ExistingTargetUntouched(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	parent := t.TempDir()
	mustMkdir := func(name string) {
		if err := os.Mkdir(filepath.Join(parent, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mustMkdir("空目录")
	mustMkdir("有东西")
	for _, name := range []string{"文件", "有东西/别的"} {
		if err := os.WriteFile(filepath.Join(parent, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("没有这个", filepath.Join(parent, "断的链接")); err != nil {
		t.Fatal(err)
	}
	names := directoryNames(t, parent)
	for _, name := range names {
		_, err := Take(context.Background(), TakeRequest{DatabasePath: databasePath, TargetDir: filepath.Join(parent, name), Program: currentProgram(t)})
		requireProblem(t, name, err, CodeTargetExists, "")
	}
	if got := directoryNames(t, parent); !slices.Equal(got, names) {
		t.Errorf("目录里从 %v 变成了 %v", names, got)
	}
}

// 放在留不住的地方时要提醒；普通磁盘、判断不了时不说
func TestStorageWarnings(t *testing.T) {
	want := map[database.StorageKind]int{database.StorageContainerLayer: 1, database.StorageMemory: 1, database.StorageOrdinary: 0, database.StorageUnknown: 0}
	for kind, count := range want {
		if got := storageWarnings(kind); len(got) != count {
			t.Errorf("文件系统种类 %d：%v，want %d 条", kind, got, count)
		}
	}
}

func TestTake_Refusals(t *testing.T) {
	ctx := context.Background()
	databasePath := newDataDir(t, "shop")

	t.Run("没有主库", func(t *testing.T) {
		empty := t.TempDir()
		target := filepath.Join(t.TempDir(), "b1")
		_, err := Take(ctx, TakeRequest{DatabasePath: filepath.Join(empty, "main.db"), TargetDir: target, Program: currentProgram(t)})
		requireProblem(t, "没有主库", err, CodeDatabaseMissing, "")
		if names := directoryNames(t, empty); len(names) != 0 {
			t.Errorf("不该新建库：%v", names)
		}
	})
	t.Run("空间不够", func(t *testing.T) {
		parent := t.TempDir()
		tk := taker{roles: roles, freeBytes: func(string) (int64, error) { return spaceReserve + 100, nil }, copyDatabases: sqlitefile.CopyAtSameInstant, inspect: sqlitefile.InspectStandalone}
		_, err := tk.take(ctx, TakeRequest{DatabasePath: databasePath, TargetDir: filepath.Join(parent, "b1"), Program: currentProgram(t)})
		problem := requireProblem(t, "空间不够", err, CodeNoSpace, "")
		if !strings.Contains(problem.Message, "16.0 MiB") {
			t.Errorf("要说清差多少：%s", problem.Message)
		}
		if names := directoryNames(t, parent); len(names) != 0 {
			t.Errorf("不够时不该动手写：%v", names)
		}
	})
	t.Run("目标只读", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root 不受目录权限限制")
		}
		parent := t.TempDir()
		if err := os.Chmod(parent, 0o500); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(parent, 0o700)
		for _, target := range []string{"b1", "再下一层/b1"} {
			_, err := Take(ctx, TakeRequest{DatabasePath: databasePath, TargetDir: filepath.Join(parent, target), Program: currentProgram(t)})
			requireProblem(t, target, err, CodeNotWritable, "")
		}
	})
	t.Run("主控的库坏了", func(t *testing.T) {
		broken := newDataDir(t, "shop")
		content, err := os.ReadFile(broken)
		if err != nil {
			t.Fatal(err)
		}
		clear(content[len(content)/4 : len(content)/2])
		if err := os.WriteFile(broken, content, 0o600); err != nil {
			t.Fatal(err)
		}
		parent := t.TempDir()
		_, err = Take(ctx, TakeRequest{DatabasePath: broken, TargetDir: filepath.Join(parent, "b1"), Program: currentProgram(t)})
		requireProblem(t, "库坏了", err, CodeDatabaseDamaged, "")
		if names := directoryNames(t, parent); len(names) != 0 {
			t.Errorf("留下了 %v", names)
		}
	})
}

// 写到一半出错或被停掉：什么都不留下，主控的库不受影响
func TestTake_FailureLeavesNothing(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	original := snapshotTree(t, filepath.Dir(databasePath))
	cases := map[string]struct {
		cause error
		code  Code
	}{
		"磁盘满": {&os.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC}, CodeDiskFull},
		"被停掉": {context.Canceled, CodeInterrupted},
		"别的":  {errors.New("读不出来"), CodeFailed},
	}
	for name, c := range cases {
		parent := t.TempDir()
		tk := taker{roles: roles, freeBytes: freeBytes, copyDatabases: func(_ context.Context, main sqlitefile.CopyPlan, _ ...sqlitefile.CopyPlan) (time.Time, error) {
			if err := os.WriteFile(main.Target, []byte("写了一半"), 0o600); err != nil {
				t.Fatal(err)
			}
			return time.Time{}, c.cause
		}}
		_, err := tk.take(context.Background(), TakeRequest{DatabasePath: databasePath, TargetDir: filepath.Join(parent, "b1"), Program: currentProgram(t)})
		requireProblem(t, name, err, c.code, "")
		if names := directoryNames(t, parent); len(names) != 0 {
			t.Errorf("%s：留下了 %v", name, names)
		}
	}
	requireSameTree(t, "备份失败后", filepath.Dir(databasePath), original)
}

// 系统真的不让写了（给进程设文件大小上限，写到一半写不下去）：同样什么都不留下
func TestTake_RealWriteLimit(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	addFiller(t, databasePath, 4<<20)
	parent := t.TempDir()
	out, err := helperCommand("take-limited", databasePath, filepath.Join(parent, "b1"), 2<<20).Output()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || !exit.Exited() {
		t.Fatalf("应当失败退出：err=%v，输出 %s", err, out)
	}
	if !strings.Contains(string(out), "复制库没成") {
		t.Errorf("应当是复制时失败的：%s", out)
	}
	if names := directoryNames(t, parent); len(names) != 0 {
		t.Errorf("留下了 %v", names)
	}
}

// addFiller 让主库大一些（字节）
func addFiller(t testing.TB, databasePath string, size int) {
	t.Helper()
	db := openDatabase(t, databasePath)
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE filler (id INTEGER PRIMARY KEY, body BLOB)`); err != nil {
		t.Fatal(err)
	}
	const chunk = 1 << 20
	for range size / chunk {
		if _, err := db.Exec(`INSERT INTO filler (body) VALUES (randomblob(?))`, chunk); err != nil {
			t.Fatal(err)
		}
	}
}

// 在各个时刻强行杀掉：目标目录要么没有、要么是完整的一份；杀掉时留下的临时目录由下一次备份清掉，还在写的不动
func TestTake_KilledAnytime(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	addFiller(t, databasePath, 16<<20)
	program := currentProgram(t)
	parent := t.TempDir()
	halfWritten := 0
	for i := range 8 {
		target := filepath.Join(parent, fmt.Sprintf("b%d", i))
		cmd := helperCommand("take", databasePath, target, 0)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		waitForWork(t, parent)
		time.Sleep(time.Duration(i) * 3 * time.Millisecond)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if len(workDirs(t, parent)) > 0 {
			halfWritten++
		}
		if found, _ := exists(target); found {
			if _, err := Verify(context.Background(), target, program); err != nil {
				t.Errorf("第 %d 次：目标目录里是半份备份：%v", i, err)
			}
		}
	}
	if halfWritten == 0 {
		t.Fatal("没有一次杀在写到一半的时候，这个测试没测到东西")
	}

	// 另一个进程正在写的临时目录不动
	inUse, err := createWorkDir(parent, backupWorkPrefix)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Take(context.Background(), TakeRequest{DatabasePath: databasePath, TargetDir: filepath.Join(parent, "last"), Program: program}); err != nil {
		t.Fatal(err)
	}
	if got := workDirs(t, parent); len(got) != 1 || got[0] != filepath.Base(inUse.path) {
		t.Errorf("临时目录还有 %v，want 只剩正在用的 %s", got, filepath.Base(inUse.path))
	}
	if err := inUse.discard(); err != nil {
		t.Fatal(err)
	}
}

func workDirs(t testing.TB, parent string) []string {
	t.Helper()
	return slices.DeleteFunc(directoryNames(t, parent), func(name string) bool { return !strings.HasPrefix(name, backupWorkPrefix) })
}

// waitForWork 等那个进程开始往临时目录里写（开始时会先清掉上一次的，所以等到有库文件为止）
func waitForWork(t testing.TB, parent string) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		written, err := filepath.Glob(filepath.Join(parent, backupWorkPrefix+"*", "master.db"))
		if err != nil {
			t.Fatal(err)
		}
		if len(written) > 0 {
			return
		}
	}
	t.Fatal("20 秒没开始写")
}
