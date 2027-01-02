package atlhyper_master

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/recurjournal"
	"AtlHyper/atlhyper_master/wiring"
)

// 改版前的数据目录（只有主库）：复发日志库在主库旁边建出来
func TestOpenRecurrenceJournal_BesideMainDB(t *testing.T) {
	dir := t.TempDir()
	journal, err := wiring.OpenRecurrenceJournal(sqliteAt(t, filepath.Join(dir, "master.db")))
	if err != nil || journal == nil {
		t.Fatal("打得开时应返回日志库")
	}
	defer journal.Close()
	if _, err := os.Stat(filepath.Join(dir, recurjournal.FileName)); err != nil {
		t.Fatalf("建在主库旁边: %v", err)
	}
	if rows, err := journal.ListPending(context.Background()); err != nil || len(rows) != 0 {
		t.Fatalf("没有要补的: %v %v", rows, err)
	}
}

// 打不开（目录建不出来）：返回 nil，主控照常启动（复发只排在内存里，与没有日志时一样）
func TestOpenRecurrenceJournal_UnavailableReturnsNil(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	journal, err := wiring.OpenRecurrenceJournal(sqliteAt(t, filepath.Join(blocker, "master.db")))
	if journal != nil {
		_ = journal.Close()
		t.Fatal("打不开时返回 nil")
	}
	if err != nil {
		t.Fatalf("打不开不挡启动：%v", err)
	}
}

// 日志库比代码新（被更新的版本升级过、又换回这版镜像）：返回错误，主控启动失败
func TestOpenRecurrenceJournal_NewerThanCodeFailsStartup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, recurjournal.FileName)
	journal, err := recurjournal.OpenRecurrenceJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = journal.Close()
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`INSERT INTO goose_db_version (version_id, is_applied) SELECT MAX(version_id) + 1, 1 FROM goose_db_version`); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()

	got, err := wiring.OpenRecurrenceJournal(sqliteAt(t, filepath.Join(dir, "master.db")))
	if got != nil {
		_ = got.Close()
	}
	if !errors.Is(err, database.ErrSchemaNewerThanCode) {
		t.Fatalf("应让启动失败：%v", err)
	}
}

// sqliteAt path 那里的 SQLite 主库；不打开它，只用来问复发日志在哪
func sqliteAt(t *testing.T, path string) *database.DB {
	t.Helper()
	engine, err := database.EngineFor("sqlite")
	if err != nil {
		t.Fatal(err)
	}
	return &database.DB{Engine: engine, Path: path}
}
