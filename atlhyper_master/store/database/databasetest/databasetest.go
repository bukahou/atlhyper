// Package databasetest 测试用的主库：各处的测试都从这里要库，不自己认是哪一种。
//
// 用哪一种由环境变量 ATLHYPER_TEST_DB_TYPE 定（取值同 MASTER_DB_TYPE），没设时是 SQLite：
// 同一组测试换一种数据库再跑一遍，只改这一个变量。语句的写法向库自己要（db.Engine.Dialect()），两边不会对不上。
//
// 只有 SQLite 才有的事（库文件在哪、把库退回旧版本、占住写锁）在 sqlitetest 里，用它的测试不跟着换
package databasetest

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	_ "AtlHyper/atlhyper_master/store/database/engines" // 登记认得的那几种数据库
	"AtlHyper/atlhyper_master/store/database/mysql/mysqltest"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
)

const (
	// KindVariable 用哪一种数据库跑测试
	KindVariable = "ATLHYPER_TEST_DB_TYPE"
	defaultKind  = "sqlite"
	mysqlKind    = "mysql"
)

// Kind 一种数据库怎么给测试用
type Kind struct {
	// Open 一个迁移好的库（只有种子数据），测试结束时收掉
	Open func(t testing.TB) *database.DB
	// Empty 一个什么表都没有的库怎么连，测试结束时收掉。打开与关上由调用方做，关上再打开还是这一个库
	Empty func(t testing.TB) database.Config
	// refuseWrites 见 RefuseWrites
	refuseWrites func(t testing.TB, db *database.DB, event, table, when string) (lift func())
}

// kinds 有测试用的库的那几种，键是 MASTER_DB_TYPE 的取值；加一种数据库，在这里加一行
var kinds = map[string]Kind{
	defaultKind: {Open: sqlitetest.Open, Empty: sqlitetest.Empty, refuseWrites: refuseByTrigger},
	mysqlKind:   {Open: openMySQL, Empty: emptyMySQL, refuseWrites: refuseByConstraint},
}

// emptyMySQL 点名要在 MySQL 上跑、却没给哪一台时算失败：跳过的话，整组没跑也是绿的
func emptyMySQL(t testing.TB) database.Config {
	t.Helper()
	if os.Getenv(mysqltest.AddressVariable) == "" {
		t.Fatalf("%s 是 %s，没有设 %s", KindVariable, mysqlKind, mysqltest.AddressVariable)
	}
	return database.Config{Type: mysqlKind, DSN: mysqltest.Address(t)}
}

func openMySQL(t testing.TB) *database.DB {
	t.Helper()
	db, err := database.NewDatabase(emptyMySQL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// Open 一个迁移好的库（只有种子数据），测试结束时收掉。
// 仓库由调用方自己接（repo.Init）：本包不依赖仓库层，仓库层自己的测试也能用
func Open(t testing.TB) *database.DB {
	t.Helper()
	return chosen(t).Open(t)
}

// Empty 一个什么表都没有的库怎么连，见 Kind.Empty
func Empty(t testing.TB) database.Config {
	t.Helper()
	return chosen(t).Empty(t)
}

func chosen(t testing.TB) Kind {
	t.Helper()
	kind, err := kindFor(os.Getenv(KindVariable))
	if err != nil {
		t.Fatal(err)
	}
	return kind
}

// kindFor 空的是 SQLite
func kindFor(name string) (Kind, error) {
	if name == "" {
		name = defaultKind
	}
	if _, err := database.EngineFor(name); err != nil {
		return Kind{}, fmt.Errorf("%s 是 %q：%w", KindVariable, name, err)
	}
	kind, known := kinds[name]
	if !known {
		return Kind{}, fmt.Errorf("%s 是 %q：还没有给测试用的库，有的是 %s", KindVariable, name,
			strings.Join(slices.Sorted(maps.Keys(kinds)), "、"))
	}
	return kind, nil
}
