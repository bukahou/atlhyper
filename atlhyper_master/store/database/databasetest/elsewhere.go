package databasetest

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 一种假的数据库：不是本机一个文件、要连接地址，别的都照 SQLite（真的存在地址里写的那个文件里）。
// 拿它测不是本机文件的那几种各处怎么说；RegisterElsewhere 之后才认得，主控没有它
const (
	// ElsewhereKind 它的类型名
	ElsewhereKind = "elsewhere"
	// ElsewhereName 它的库名：可以写进日志与报错
	ElsewhereName = "atlhyper_test"
	// ElsewherePassword 它的连接地址里的密码：不该出现在日志与报错里
	ElsewherePassword = "test-only-password"
)

const elsewhereAddressHead = "tester:" + ElsewherePassword + "@file:"

// ElsewhereDSN 连到 path 那个文件的连接地址
func ElsewhereDSN(path string) string { return elsewhereAddressHead + path }

var registerElsewhere = sync.OnceFunc(func() {
	sqlite, err := database.EngineFor(defaultKind)
	if err != nil {
		panic(err)
	}
	database.RegisterEngine(ElsewhereKind, elsewhere{sqlite})
	kinds[ElsewhereKind] = Kind{Open: openElsewhere, Empty: emptyElsewhere, refuseWrites: refuseByTrigger}
})

// RegisterElsewhere 在这个测试进程里登记它；可以调多次
func RegisterElsewhere() { registerElsewhere() }

func emptyElsewhere(t testing.TB) database.Config {
	t.Helper()
	return database.Config{Type: ElsewhereKind, DSN: ElsewhereDSN(filepath.Join(t.TempDir(), "elsewhere.db"))}
}

func openElsewhere(t testing.TB) *database.DB {
	t.Helper()
	db, err := database.NewDatabase(emptyElsewhere(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

type elsewhere struct{ database.Engine }

// ElsewhereJournal 它的复发日志，就在主库里：没有自己的文件，什么都不记
type ElsewhereJournal struct{}

func (ElsewhereJournal) RecordPending(context.Context, database.PendingRecurrence) error { return nil }

func (ElsewhereJournal) ClearPending(context.Context, string, time.Time) error { return nil }

func (ElsewhereJournal) ListPending(context.Context) ([]database.PendingRecurrence, error) {
	return nil, nil
}

func (ElsewhereJournal) Close() error { return nil }

func (elsewhere) OpenRecurrenceJournal(*database.DB) (database.RecurrenceJournal, string, error) {
	return ElsewhereJournal{}, "", nil
}

func (elsewhere) KeptInLocalFile() bool { return false }

func (elsewhere) DatabaseName(database.Config) string { return ElsewhereName }

// Open 地址不对时把整个地址带进报错，真的驱动有的就是这样
func (e elsewhere) Open(cfg database.Config) (*sql.DB, error) {
	path, found := strings.CutPrefix(cfg.DSN, elsewhereAddressHead)
	if !found || cfg.Path != "" {
		return nil, fmt.Errorf("连不上 %s（文件路径 %q）", cfg.DSN, cfg.Path)
	}
	return e.Engine.Open(database.Config{Path: path})
}

func (e elsewhere) CheckWritable(ctx context.Context, conn *sql.DB, cfg database.Config) error {
	return e.Engine.CheckWritable(ctx, conn, database.Config{Path: strings.TrimPrefix(cfg.DSN, elsewhereAddressHead)})
}
