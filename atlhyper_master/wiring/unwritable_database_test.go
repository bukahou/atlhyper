package wiring

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/recurjournal"
)

// existingDataDir 以前的主控建好、正常停下之后的数据目录：两个库都在
func existingDataDir(t *testing.T) (mainPath string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root 不受文件权限限制，造不出写不进的库")
	}
	mainPath = filepath.Join(t.TempDir(), "master.db")
	db, err := openMainDBKeepOpen(t, mainDBConfig(mainPath, mainDBKeyA))
	if err != nil {
		t.Fatal(err)
	}
	journal, err := OpenRecurrenceJournal(&database.DB{Engine: sqliteEngine(t), Path: mainPath})
	if err != nil || journal == nil {
		t.Fatal(err)
	}
	if err := errors.Join(db.Conn.Close(), journal.Close()); err != nil {
		t.Fatal(err)
	}
	return mainPath
}

func wantExplained(t *testing.T, err error, path string) {
	t.Helper()
	if !errors.Is(err, database.ErrNotWritable) {
		t.Fatalf("应当启动失败、认得出是写不进：%v", err)
	}
	for _, want := range []string{path, fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()), "0444", "fsGroup", "chown"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("错误里应写明 %q（哪个文件、归谁、谁在跑、怎么办）：%v", want, err)
		}
	}
}

// 目录写得进、主库写不进（换了运行身份、旧文件归别的用户时就是这样）：启动失败，不带着一个什么都存不下的库跑
func TestOpenMainDatabase_ReadOnlyFileRefused(t *testing.T) {
	path := existingDataDir(t)
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	_, err := openMainDBForTest(t, mainDBConfig(path, mainDBKeyA))
	wantExplained(t, err, path)

	// 对照：照它说的改好权限（连同试着打开时新建的附属文件）之后照常起来
	files, err := filepath.Glob(filepath.Join(filepath.Dir(path), "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if err := os.Chmod(file, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := openMainDBForTest(t, mainDBConfig(path, mainDBKeyA)); err != nil {
		t.Errorf("写得进时应照常起来：%v", err)
	}
}

// 目录写不进：同样写明是目录
func TestOpenMainDatabase_ReadOnlyDirectoryRefused(t *testing.T) {
	path := existingDataDir(t)
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	_, err := openMainDBForTest(t, mainDBConfig(path, mainDBKeyA))
	if !errors.Is(err, database.ErrNotWritable) || !strings.Contains(err.Error(), dir+"（") || !strings.Contains(err.Error(), "0555") {
		t.Errorf("应当写明目录写不进：%v", err)
	}
}

// 库的路径按工作目录写的（镜像里默认就是 data/master.db）：说明里写绝对路径，照着就能找到
func TestOpenMainDatabase_ReadOnlyFileNamesAbsolutePath(t *testing.T) {
	path := existingDataDir(t)
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Dir(filepath.Dir(path)))
	relative := filepath.Join(filepath.Base(filepath.Dir(path)), filepath.Base(path))
	_, err := openMainDBForTest(t, mainDBConfig(relative, mainDBKeyA))
	wantExplained(t, err, path)
}

// 只有复发日志库写不进：同样启动失败
func TestOpenRecurrenceJournal_ReadOnlyFileRefused(t *testing.T) {
	path := existingDataDir(t)
	journalPath := recurjournal.PathBeside(path)
	if err := os.Chmod(journalPath, 0o444); err != nil {
		t.Fatal(err)
	}
	journal, err := OpenRecurrenceJournal(&database.DB{Engine: sqliteEngine(t), Path: path})
	if journal != nil {
		_ = journal.Close()
	}
	wantExplained(t, err, journalPath)
}

// 核对写得进只是试一次再退回：库里不留东西；写锁正被别人占着（说明写得进）时不挡启动
func TestCheckWritable_LeavesNothing(t *testing.T) {
	path := existingDataDir(t)
	db, err := openMainDBForTest(t, mainDBConfig(path, mainDBKeyA))
	if err != nil {
		t.Fatal(err)
	}
	count := func() (n int) {
		if err := db.Conn.QueryRow(`SELECT COUNT(*) FROM sqlite_master`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := count()
	if err := db.Engine.CheckWritable(t.Context(), db.Conn, database.Config{Path: path}); err != nil || count() != before {
		t.Errorf("试写之后库里多了东西（%d → %d）或出错：%v", before, count(), err)
	}
}
