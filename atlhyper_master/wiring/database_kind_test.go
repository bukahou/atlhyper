package wiring

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/databasetest"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/common/logger/loggertest"
)

// sqliteEngine SQLite 的那一套
func sqliteEngine(t *testing.T) database.Engine {
	t.Helper()
	engine, err := database.EngineFor("sqlite")
	if err != nil {
		t.Fatal(err)
	}
	return engine
}

// 没登记的数据库类型：启动失败，写出类型；不建库
func TestOpenMainDatabase_UnknownType(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "master.db")
	cfg := mainDBConfig(path, mainDBKeyA)
	cfg.Database.Type = "no-such-database"
	if _, err := openMainDBForTest(t, cfg); err == nil || err.Error() != "failed to init database: unsupported database type: no-such-database" {
		t.Errorf("%v", err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("不该建目录（%v）", err)
	}
}

// elsewhereEngine 不是本机文件、不由本程序备份的那一种；其余照 SQLite
func elsewhereEngine(t *testing.T) database.Engine {
	t.Helper()
	databasetest.RegisterElsewhere()
	engine, err := database.EngineFor(databasetest.ElsewhereKind)
	if err != nil {
		t.Fatal(err)
	}
	return engine
}

// 不在本机文件里的那种：连接地址没填就启动失败；填了照常打开，不看 MASTER_DB_PATH 那里的文件（换到一半的还原也不挡），
// 在那里什么都不建，日志里没有密码
func TestOpenMainDatabase_NotInLocalFile(t *testing.T) {
	elsewhereEngine(t)
	dir := t.TempDir()
	cfg := mainDBConfig(filepath.Join(dir, "master.db"), mainDBKeyA)
	if err := os.Mkdir(filepath.Join(dir, "before-restore-20260101T000000Z.unfinished"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := openMainDBForTest(t, cfg); err == nil || !strings.Contains(err.Error(), "上次还原换到一半") { // 对照：SQLite 的要停下
		t.Errorf("换到一半的还原没有挡住：%v", err)
	}
	cfg.Database.Type = databasetest.ElsewhereKind
	if _, err := openMainDBForTest(t, cfg); err == nil || !strings.Contains(err.Error(), "MASTER_DB_DSN: 没有填") {
		t.Errorf("没填连接地址：%v", err)
	}
	_, local := loggertest.CaptureExport(t)
	cfg.Database.DSN = databasetest.ElsewhereDSN(filepath.Join(t.TempDir(), "other.db"))
	db, err := openMainDBForTest(t, cfg)
	if err != nil {
		t.Fatal(err)
	}
	// 复发日志放在哪由它自己定：这一种就在主库里，本机没有另一个文件
	journal, err := OpenRecurrenceJournal(db)
	if _, its := journal.(databasetest.ElsewhereJournal); err != nil || !its || !strings.Contains(local.String(), "msg=复发日志库已打开") || !strings.Contains(local.String(), "in=主库") {
		t.Errorf("复发日志没有照这一种的取：%T %v\n%s", journal, err, local.String())
	}
	if logs := local.String(); strings.Contains(logs, databasetest.ElsewherePassword) || !strings.Contains(logs, "database="+databasetest.ElsewhereName) {
		t.Errorf("日志里应写库名、不写密码\n%s", logs)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Errorf("MASTER_DB_PATH 那里不该多出东西：%v", left)
	}
}

// 升级前自动留备份，只对由本程序备份的那几种；对照：同一个库按 SQLite 问就留
func TestBackUpBeforeUpgrade_OnlyWhenBackedUpHere(t *testing.T) {
	path := filepath.Join(t.TempDir(), "master.db")
	db := sqlitetest.OpenAt(t, path)
	latest := db.SchemaVersion
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	sqlitetest.Downgrade(t, path, latest-1)
	for _, c := range []struct {
		engine database.Engine
		want   int
	}{{elsewhereEngine(t), 0}, {sqliteEngine(t), 1}} {
		if err := backUpBeforeUpgrade(c.engine, path); err != nil {
			t.Fatal(err)
		}
		if kept, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "before-upgrade-v*")); len(kept) != c.want {
			t.Errorf("%T：留了 %v，应有 %d 份", c.engine, kept, c.want)
		}
	}
}
