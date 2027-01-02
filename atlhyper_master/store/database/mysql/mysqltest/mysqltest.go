// Package mysqltest 测试用的 MySQL 库：每个测试在真的 MySQL（或同一个协议的 TiDB）上有自己的一个库，用完删掉。
//
// 连哪一台由环境变量 ATLHYPER_TEST_DB_DSN 定：一个能建库、删库的账号的连接地址（库名随便写一个已有的）。
// 流水线里由 tools/realmysql/ 里的 up.sh、up-tidb.sh 起一台新的。⛔ 不要填有数据的库的地址
package mysqltest

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	driver "github.com/go-sql-driver/mysql"
)

// AddressVariable 在哪一台上建测试用的库
const AddressVariable = "ATLHYPER_TEST_DB_DSN"

var created atomic.Int64

// Address 一个新建的空库的连接地址，测试结束时删掉这个库；没给哪一台时跳过
func Address(t testing.TB) string {
	t.Helper()
	server := os.Getenv(AddressVariable)
	if server == "" {
		t.Skipf("要一台真的 MySQL：没有设 %s", AddressVariable)
	}
	cfg, err := driver.ParseDSN(server)
	if err != nil {
		t.Fatalf("%s 读不懂", AddressVariable)
	}
	admin, err := sql.Open("mysql", server)
	if err != nil {
		t.Fatalf("%s 读不懂", AddressVariable)
	}
	name := fmt.Sprintf("atlhyper_test_%d_%d", os.Getpid(), created.Add(1))
	if _, err := admin.Exec("CREATE DATABASE " + name); err != nil {
		_ = admin.Close()
		t.Fatalf("建测试用的库：%v", err)
	}
	t.Cleanup(func() {
		defer admin.Close()
		if _, err := admin.Exec("DROP DATABASE " + name); err != nil {
			t.Errorf("删测试用的库：%v", err)
		}
	})
	cfg.DBName = name
	return cfg.FormatDSN()
}

// IsTiDB 连着的是不是 TiDB；别的驱动的连接都不是。只有「这台做不到」的几样才问它，⛔ 不拿它放宽断言
func IsTiDB(t testing.TB, conn *sql.DB) bool {
	t.Helper()
	if _, ours := conn.Driver().(*driver.MySQLDriver); !ours {
		return false
	}
	var version string
	if err := conn.QueryRow(`SELECT VERSION()`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	return strings.Contains(version, "TiDB")
}
