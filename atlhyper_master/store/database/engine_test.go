package database_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/databasetest"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	_ "AtlHyper/atlhyper_master/store/database/engines"
	"AtlHyper/common/logger/loggertest"
)

// 没登记的数据库类型打不开，报错写出类型；盘上什么都不建。大小写要一样，空的也不当成默认的那种（默认值由配置给）
func TestNewDatabase_UnknownType(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	for _, kind := range []string{"no-such-database", "SQLite", ""} {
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

func init() { databasetest.RegisterElsewhere() }

// 启动日志：本机一个文件的那几种写库文件在哪、不写库名；别的写类型与库名，不写连接地址，也不提本机的文件
func TestNewDatabase_LogsWhereItIs(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		cfg     database.Config
		written []string
		not     []string
	}{
		{database.Config{Type: "sqlite", Path: filepath.Join(dir, "master.db")},
			[]string{"type=sqlite", "msg=库文件", "path=" + filepath.Join(dir, "master.db")}, []string{"type=sqlite database="}},
		{database.Config{Type: databasetest.ElsewhereKind, DSN: databasetest.ElsewhereDSN(filepath.Join(dir, "other.db"))},
			[]string{"type=elsewhere", "database=" + databasetest.ElsewhereName}, []string{"msg=库文件", "other.db", databasetest.ElsewherePassword, "tester"}},
	} {
		exported, local := loggertest.CaptureExport(t)
		db, err := database.NewDatabase(c.cfg)
		if err != nil {
			t.Fatal(err)
		}
		_ = db.Close()
		for _, want := range c.written {
			if !strings.Contains(local.String(), want) {
				t.Errorf("%s：日志里应有 %s\n%s", c.cfg.Type, want, local.String())
			}
		}
		for _, secret := range c.not {
			if strings.Contains(local.String(), secret) || strings.Contains(fmt.Sprint(exported.Records()), secret) {
				t.Errorf("%s：日志里不该有 %s\n%s", c.cfg.Type, secret, local.String())
			}
		}
	}
}

// 要的那一项没填：启动失败，写明是哪个变量，什么都不建
func TestNewDatabase_SettingMissing(t *testing.T) {
	for _, c := range []struct {
		cfg  database.Config
		want string
	}{
		{database.Config{Type: databasetest.ElsewhereKind, Path: "data/master.db"}, "MASTER_DB_DSN: 没有填"},
		{database.Config{Type: databasetest.ElsewhereKind, DSN: " \t"}, "MASTER_DB_DSN: 没有填"},
		{database.Config{Type: "sqlite", DSN: databasetest.ElsewhereDSN("x")}, "MASTER_DB_PATH: 没有填"},
	} {
		t.Chdir(t.TempDir())
		if _, err := database.NewDatabase(c.cfg); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s：%v，应有 %s", c.cfg.Type, err, c.want)
		}
		if made, _ := os.ReadDir("."); len(made) > 0 {
			t.Errorf("%s：不该建 %v", c.cfg.Type, made)
		}
	}
}

// 驱动把连接地址带进了报错：遮掉，别的照写，原来的错误照样认得出
func TestNewDatabase_AddressNotInError(t *testing.T) {
	wrong := "tester:" + databasetest.ElsewherePassword + "@nowhere"
	_, err := database.NewDatabase(database.Config{Type: databasetest.ElsewhereKind, DSN: wrong})
	if err == nil || !strings.Contains(err.Error(), "连不上 （连接地址，不写出来）") {
		t.Fatalf("%v", err)
	}
	if strings.Contains(err.Error(), databasetest.ElsewherePassword) {
		t.Errorf("报错里有密码：%v", err)
	}
	cause := err
	for errors.Unwrap(cause) != nil {
		cause = errors.Unwrap(cause)
	}
	if !strings.Contains(cause.Error(), wrong) { // 对照：驱动给的那条里确实有地址
		t.Errorf("这条没测到什么：%v", cause)
	}
}

// 不由本程序备份的库要升级表结构时，升级之前留一条提醒，写明从第几版升到第几版；新库、已经是最新的不提醒。
// 本机文件的那种有自动留的备份，不提醒
func TestNewDatabase_WarnsBeforeUpgradeWithoutBackup(t *testing.T) {
	const warned = "程序没有备份"
	path := filepath.Join(t.TempDir(), "master.db")
	elsewhere := database.Config{Type: databasetest.ElsewhereKind, DSN: databasetest.ElsewhereDSN(path)}
	open := func(cfg database.Config) (string, int64) {
		t.Helper()
		_, local := loggertest.CaptureExport(t)
		db, err := database.NewDatabase(cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		return local.String(), db.SchemaVersion
	}
	logs, latest := open(elsewhere)
	if strings.Contains(logs, warned) {
		t.Errorf("新库没有要备份的\n%s", logs)
	}
	if logs, _ = open(elsewhere); strings.Contains(logs, warned) {
		t.Errorf("没有要升级的\n%s", logs)
	}
	sqlitetest.Downgrade(t, path, latest-2)
	logs, _ = open(elsewhere)
	before, _, upgraded := strings.Cut(logs, "已执行表结构迁移")
	if want := fmt.Sprintf("from=%d to=%d", latest-2, latest); !upgraded || !strings.Contains(before, "level=WARN") || !strings.Contains(before, warned) ||
		!strings.Contains(before, want) || !strings.Contains(before, "database="+databasetest.ElsewhereName) {
		t.Errorf("升级之前应提醒没有备份，写明 %s\n%s", want, logs)
	}
	sqlitetest.Downgrade(t, path, latest-2)
	if logs, _ = open(database.Config{Type: "sqlite", Path: path}); strings.Contains(logs, warned) {
		t.Errorf("本机文件的不在这里提醒\n%s", logs)
	}
}
