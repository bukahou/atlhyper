package database_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	_ "AtlHyper/atlhyper_master/store/database/engines"
	"AtlHyper/common/logger/loggertest"
)

// 没登记的数据库类型打不开，报错写出类型；盘上什么都不建。大小写要一样，空的也不当成默认的那种（默认值由配置给）
func TestNewDatabase_UnknownType(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	for _, kind := range []string{"mysql", "SQLite", ""} {
		_, err := database.NewDatabase(database.Config{Type: kind, Path: filepath.Join(dir, "master.db")})
		if err == nil || err.Error() != "unsupported database type: "+kind {
			t.Errorf("%q：%v", kind, err)
		}
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("不该建目录（%v）", err)
	}
}

// 打开的库带着它那一种的那一套；同一个名字、空的名字登记不进去
func TestEngineFor(t *testing.T) {
	db, err := database.NewDatabase(database.Config{Type: "sqlite", Path: filepath.Join(t.TempDir(), "master.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	engine, err := database.EngineFor("sqlite")
	if err != nil || db.Engine != engine {
		t.Fatalf("%v %v", db.Engine, err)
	}
	if newest, err := engine.CodeSchemaVersion(); err != nil || db.SchemaVersion != newest {
		t.Errorf("开好的库是第 %d 版，这版代码认得第 %d 版（%v）", db.SchemaVersion, newest, err)
	}
	for _, name := range []string{"sqlite", ""} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%q 不该登记得进去", name)
				}
			}()
			database.RegisterEngine(name, engine)
		}()
	}
}

// elsewhere 不是本机文件的数据库；其余照 SQLite
type elsewhere struct{ database.Engine }

func (elsewhere) KeptInLocalFile() bool { return false }

func init() {
	engine, err := database.EngineFor("sqlite")
	if err != nil {
		panic(err)
	}
	database.RegisterEngine("elsewhere", elsewhere{engine})
}

// 启动日志写库文件在哪，只对库就是本机一个文件的那几种
func TestNewDatabase_LogsFileOnlyWhenKeptInOne(t *testing.T) {
	for kind, want := range map[string]bool{"sqlite": true, "elsewhere": false} {
		_, local := loggertest.CaptureExport(t)
		db, err := database.NewDatabase(database.Config{Type: kind, Path: filepath.Join(t.TempDir(), "master.db")})
		if err != nil {
			t.Fatal(err)
		}
		_ = db.Close()
		if got := strings.Contains(local.String(), "msg=库文件"); got != want || !strings.Contains(local.String(), "type="+kind) {
			t.Errorf("%s：写没写库文件 %v，应为 %v\n%s", kind, got, want, local.String())
		}
	}
}
