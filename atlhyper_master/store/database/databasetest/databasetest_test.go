package databasetest

import (
	"fmt"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
)

// elsewhere 一种假的数据库：不在本机文件里，其余照 SQLite
type elsewhere struct{ database.Engine }

func (elsewhere) KeptInLocalFile() bool { return false }

func init() {
	sqlite, err := database.EngineFor(defaultKind)
	if err != nil {
		panic(err)
	}
	database.RegisterEngine("elsewhere", elsewhere{sqlite})
	database.RegisterEngine("no-test-database", elsewhere{sqlite})
	empty := func(t testing.TB) database.Config {
		cfg := kinds[defaultKind].Empty(t)
		cfg.Type = "elsewhere"
		return cfg
	}
	kinds["elsewhere"] = Kind{Empty: empty, Open: func(t testing.TB) *database.DB { return openConfigured(t, empty(t)) }}
}

func openConfigured(t testing.TB, cfg database.Config) *database.DB {
	t.Helper()
	db, err := database.NewDatabase(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// 没设、设成空的是 SQLite；设了别的就给那一种，库与语句的写法都跟着换
func TestOpen_KindFromEnvironment(t *testing.T) {
	for set, want := range map[string]string{"": "sqlite", "sqlite": "sqlite", "elsewhere": "elsewhere"} {
		t.Run(fmt.Sprintf("%q", set), func(t *testing.T) {
			t.Setenv(KindVariable, set)
			engine, err := database.EngineFor(want)
			if err != nil {
				t.Fatal(err)
			}
			db := Open(t)
			if newest, err := engine.CodeSchemaVersion(); err != nil || db.Engine != engine || db.SchemaVersion != newest {
				t.Errorf("给的是 %T、第 %d 版，应是 %T、第 %d 版（%v）", db.Engine, db.SchemaVersion, engine, newest, err)
			}
			cfg := Empty(t)
			if cfg.Type != want {
				t.Errorf("空库是 %s，应是 %s", cfg.Type, want)
			}
			// 还没建过表；关掉再打开是同一个库
			if _, err := openConfigured(t, cfg).Conn.Exec(`UPDATE ai_provider_models SET context_window = 7`); err != nil {
				t.Fatal(err)
			}
			var left int
			if err := openConfigured(t, cfg).Conn.QueryRow(`SELECT COUNT(*) FROM ai_provider_models WHERE context_window <> 7`).Scan(&left); err != nil || left != 0 {
				t.Errorf("再打开时不是同一个库：%d %v", left, err)
			}
		})
	}
}

// 每次给的是各自的库
func TestOpen_EachItsOwn(t *testing.T) {
	first, second := Open(t), Open(t)
	if _, err := first.Conn.Exec(`DELETE FROM ai_provider_models`); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := second.Conn.QueryRow(`SELECT COUNT(*) FROM ai_provider_models`).Scan(&left); err != nil || left == 0 {
		t.Errorf("两次给的是同一个库：%d %v", left, err)
	}
}

// 换不成的说清楚：名字没登记（含大小写不同），或登记了、只是还没有给测试用的库
func TestKindFor_NotAvailable(t *testing.T) {
	for name, want := range map[string]string{
		"mysql":            `ATLHYPER_TEST_DB_TYPE 是 "mysql"：unsupported database type: mysql`,
		"SQLite":           `ATLHYPER_TEST_DB_TYPE 是 "SQLite"：unsupported database type: SQLite`,
		"no-test-database": `ATLHYPER_TEST_DB_TYPE 是 "no-test-database"：还没有给测试用的库，有的是 elsewhere、sqlite`,
	} {
		if _, err := kindFor(name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s：%v，应有 %s", name, err, want)
		}
	}
}
