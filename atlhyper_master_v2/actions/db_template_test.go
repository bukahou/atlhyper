package actions

import (
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
)

// 每个测试要一个空库：全部迁移在 -race 下一次要一秒多，这个包有两百多个测试用到库。
// 整个测试进程只迁移一次，存成模板文件；每个测试复制一份再打开（打开时照常跑迁移，版本已是最新，只核对不重做）
var migratedTemplate struct {
	once sync.Once
	dir  string
	path string
	err  error
}

func TestMain(m *testing.M) {
	code := m.Run()
	if migratedTemplate.dir != "" {
		_ = os.RemoveAll(migratedTemplate.dir)
	}
	os.Exit(code)
}

// templatePath 迁移好的空库文件（WAL 已并回主文件，复制这一个文件就是完整的库）
func templatePath(t *testing.T) string {
	t.Helper()
	migratedTemplate.once.Do(func() {
		dir, err := os.MkdirTemp("", "actions-db-template-")
		if err != nil {
			migratedTemplate.err = err
			return
		}
		migratedTemplate.dir = dir
		path := filepath.Join(dir, "template.db")
		db, err := database.NewDatabase(database.Config{Type: "sqlite", Path: path}, sqlite.NewDialect())
		if err != nil {
			migratedTemplate.err = err
			return
		}
		if _, err := db.Conn.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
			migratedTemplate.err = err
		}
		if err := db.Conn.Close(); err != nil && migratedTemplate.err == nil {
			migratedTemplate.err = err
		}
		migratedTemplate.path = path
	})
	if migratedTemplate.err != nil {
		t.Fatalf("准备迁移好的空库：%v", migratedTemplate.err)
	}
	return migratedTemplate.path
}

func dbForTest(t *testing.T) *database.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "t.db")
	if err := copyFile(templatePath(t), path); err != nil {
		t.Fatal(err)
	}
	db, err := database.NewDatabase(database.Config{Type: "sqlite", Path: path}, sqlite.NewDialect())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Conn.Close() })
	repo.Init(db, sqlite.NewDialect())
	return db
}

func copyFile(from, to string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return err
	}
	return dst.Close()
}
