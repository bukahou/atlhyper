package mysql

import (
	"context"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/mysql/mysqltest"
	driver "github.com/go-sql-driver/mysql"
)

const testPassword = "test-only-password"

func openEmpty(t *testing.T) (database.Config, *testDatabase) {
	t.Helper()
	cfg := database.Config{Type: "mysql", DSN: mysqltest.Address(t)}
	conn, err := open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return cfg, &testDatabase{DB: conn, t: t}
}

func TestOpen_Settings(t *testing.T) {
	_, db := openEmpty(t)
	if got := db.text(`SELECT CONCAT(@@session.time_zone, ' ', @@session.collation_connection)`); got != "+00:00 utf8mb4_bin" {
		t.Errorf("时区与排序规则是 %q", got)
	}
	db.exec(`CREATE TABLE t (id INT PRIMARY KEY, short VARCHAR(3) NOT NULL) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin`)
	db.exec(`INSERT INTO t VALUES (1, 'abc')`)
	if _, err := db.Exec(`INSERT INTO t VALUES (2, 'abcd')`); errorNumber(err) != 1406 {
		t.Errorf("超长的应当报错、不截断，得到 %v", err)
	}
	res, err := db.Exec(`UPDATE t SET short = 'abc' WHERE id = 1`)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Errorf("值没变的那一行也要算对上，影响行数是 %d", n)
	}
}

func TestCheckWritable_LeavesNothing(t *testing.T) {
	cfg, db := openEmpty(t)
	for range 2 {
		if err := checkWritable(context.Background(), db.DB, cfg); err != nil {
			t.Fatal(err)
		}
	}
	if got := db.text(`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE()`); got != "0" {
		t.Errorf("试写之后库里留下了 %s 张表", got)
	}
}

// 只读的账号、没有的库、密码不对：各写明是哪一种、怎么办，不带用户名以外的凭据
func TestOpen_ExplainsWhy(t *testing.T) {
	cfg, db := openEmpty(t)
	readOnly := "reader_" + databaseName(cfg)[len("atlhyper_test_"):]
	db.exec(`CREATE USER '` + readOnly + `'@'%' IDENTIFIED BY '` + testPassword + `'`)
	defer db.exec(`DROP USER '` + readOnly + `'@'%'`)
	db.exec(`GRANT SELECT ON ` + databaseName(cfg) + `.* TO '` + readOnly + `'@'%'`)
	change := func(edit func(*driver.Config)) database.Config {
		parsed, err := driver.ParseDSN(cfg.DSN)
		if err != nil {
			t.Fatal(err)
		}
		edit(parsed)
		return database.Config{Type: "mysql", DSN: parsed.FormatDSN()}
	}

	reading := change(func(c *driver.Config) { c.User, c.Passwd = readOnly, testPassword })
	conn, err := open(reading)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := checkWritable(context.Background(), conn, reading); !errors.Is(err, database.ErrNotWritable) || !strings.Contains(err.Error(), "GRANT") {
		t.Errorf("只读的账号：%v", err)
	}

	for name, tc := range map[string]struct {
		cfg  database.Config
		want string
	}{
		"没有这个库": {change(func(c *driver.Config) { c.DBName = "atlhyper_missing" }), "atlhyper_missing 不存在"},
		"密码不对":  {change(func(c *driver.Config) { c.User, c.Passwd = readOnly, "wrong-"+testPassword }), "核对 MASTER_DB_DSN"},
	} {
		_, err := open(tc.cfg)
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), testPassword) {
			t.Errorf("%s：%v", name, err)
		}
	}
}
