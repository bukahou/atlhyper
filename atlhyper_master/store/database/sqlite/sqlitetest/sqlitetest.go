// Package sqlitetest 测试用的 SQLite 库：整个测试进程只真跑一次全部迁移，把迁移好的空库存成内存里的映像；
// 之后每个测试把映像写进自己的临时目录再打开（打开时照常跑迁移，版本已是最新，只核对不重做）。
//
// 只给测试用（-race 下一次全部迁移要一秒多，测试多的包里它占了大部分用时）。
// 迁移本身的验证（空库、上一版本的已有库）在 sqlite 包里照旧真跑，不用这里的映像。
package sqlitetest

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	_ "AtlHyper/atlhyper_master/store/database/sqlite" // 登记 SQLite
)

var migrated struct {
	once  sync.Once
	image []byte
	err   error
}

// migratedImage 迁移好的空库文件的内容（WAL 已并回主文件，这一个文件就是完整的库）
func migratedImage() ([]byte, error) {
	migrated.once.Do(func() {
		dir, err := os.MkdirTemp("", "sqlitetest-")
		if err != nil {
			migrated.err = err
			return
		}
		defer os.RemoveAll(dir)
		path := filepath.Join(dir, "image.db")
		db, err := database.NewDatabase(database.Config{Type: "sqlite", Path: path})
		if err != nil {
			migrated.err = err
			return
		}
		if _, err := db.Conn.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
			_ = db.Conn.Close()
			migrated.err = err
			return
		}
		if err := db.Conn.Close(); err != nil {
			migrated.err = err
			return
		}
		migrated.image, migrated.err = os.ReadFile(path)
	})
	return migrated.image, migrated.err
}

// Open 一个迁移好的空库，放在这个测试的临时目录里，测试结束时关闭。
// 仓库由调用方自己接（repo.Init）：本包不依赖仓库层，仓库层自己的测试也能用
func Open(t testing.TB) *database.DB {
	t.Helper()
	return OpenAt(t, filepath.Join(t.TempDir(), "t.db"))
}

// Empty 一个还没有的库文件怎么打开（在这个测试的临时目录里）：第一次打开时才建，真跑全部迁移
func Empty(t testing.TB) database.Config {
	t.Helper()
	return database.Config{Type: "sqlite", Path: filepath.Join(t.TempDir(), "empty.db")}
}

// OpenAt 在 path 放一份迁移好的空库再打开，测试结束时关闭（要再次打开同一个文件的测试用）
func OpenAt(t testing.TB, path string) *database.DB {
	t.Helper()
	image, err := migratedImage()
	if err != nil {
		t.Fatalf("准备迁移好的空库：%v", err)
	}
	if err := os.WriteFile(path, image, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := database.NewDatabase(database.Config{Type: "sqlite", Path: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Conn.Close() })
	return db
}
