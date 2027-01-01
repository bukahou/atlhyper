package wiring

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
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
	cfg.Database.Type = "mysql"
	if _, err := openMainDBForTest(t, cfg); err == nil || err.Error() != "failed to init database: unsupported database type: mysql" {
		t.Errorf("%v", err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("不该建目录（%v）", err)
	}
}

// elsewhere 不由本程序备份的数据库；其余照 SQLite
type elsewhere struct{ database.Engine }

func (elsewhere) KeptInLocalFile() bool { return false }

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
	}{{elsewhere{sqliteEngine(t)}, 0}, {sqliteEngine(t), 1}} {
		if err := backUpBeforeUpgrade(c.engine, path); err != nil {
			t.Fatal(err)
		}
		if kept, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "before-upgrade-v*")); len(kept) != c.want {
			t.Errorf("%T：留了 %v，应有 %d 份", c.engine, kept, c.want)
		}
	}
}
