package mysql

import (
	"fmt"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	driver "github.com/go-sql-driver/mysql"
)

// 读不懂的地址：报错写明怎么写，⛔ 不带地址里的任何一段
func TestConnectConfig_BadAddressIsNotQuoted(t *testing.T) {
	for _, dsn := range []string{
		"alice:" + testPassword,
		"alice:" + testPassword + "@tcp(db.example.com:3306)",
		"alice:" + testPassword + "@tcp(db.example.com:3306)/atlhyper?collation=utf8mb4_bin&clientFoundRows=" + testPassword,
		"alice:" + testPassword + "@tcp(db.example.com:3306)/atlhyper?parseTime=" + testPassword,
	} {
		_, err := connectConfig(database.Config{DSN: dsn})
		if err == nil || !strings.Contains(err.Error(), "MASTER_DB_DSN") || strings.Contains(err.Error(), testPassword) || strings.Contains(err.Error(), "alice") {
			t.Errorf("报错是 %v", err)
		}
		if name := databaseName(database.Config{DSN: dsn}); strings.Contains(name, testPassword) {
			t.Errorf("库名里带着密码：%s", name)
		}
	}
	if _, err := connectConfig(database.Config{DSN: "alice:" + testPassword + "@tcp(db.example.com:3306)/"}); err == nil || !strings.Contains(err.Error(), "没有写库名") {
		t.Errorf("没写库名：%v", err)
	}
}

// 地址里写了别的，也照主控要的
func TestConnectConfig_OurSettingsWin(t *testing.T) {
	cfg, err := connectConfig(database.Config{DSN: "alice:" + testPassword + "@tcp(db.example.com:3306)/atlhyper?clientFoundRows=false&multiStatements=true&loc=Asia%2FTokyo&collation=utf8mb4_general_ci&sql_mode=%27%27&tls=skip-verify"})
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.ClientFoundRows || cfg.MultiStatements || cfg.Loc.String() != "UTC" || cfg.Collation != "utf8mb4_bin" || !strings.Contains(cfg.Params["sql_mode"], "STRICT_ALL_TABLES") {
		t.Errorf("主控要的设置没有盖过地址里的：%+v", cfg.Params)
	}
	if cfg.TLSConfig != "skip-verify" {
		t.Error("地址里写的加密连接应当照旧")
	}
}

func TestErrorNumbers(t *testing.T) {
	numbered := func(n uint16) error { return fmt.Errorf("写: %w", &driver.MySQLError{Number: n}) }
	for _, n := range []uint16{1205, 1213, 8002, 8022, 8028, 9007} {
		if !isLockTimeout(numbered(n)) {
			t.Errorf("%d 应当算稍后重试", n)
		}
	}
	for _, err := range []error{nil, fmt.Errorf("Deadlock found when trying to get lock"), numbered(1062), numbered(1406)} {
		if isLockTimeout(err) {
			t.Errorf("%v 不该算稍后重试", err)
		}
	}
	if !violatesUnique(numbered(1062)) || violatesUnique(numbered(1452)) || !violatesForeignKey(numbered(1452)) || !violatesForeignKey(numbered(1451)) || violatesForeignKey(numbered(1062)) {
		t.Error("认错了约束")
	}
}
