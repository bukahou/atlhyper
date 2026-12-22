package sqlitetest

import (
	"context"
	"database/sql"
	"testing"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/atlhyper_master_v2/database/sqlite/schema"
)

// UpgradeFrom 把 db 变成第 version 版程序停下时留在盘上的样子，再像升级后的主控那样打开它（真跑之后的全部迁移）：
// 先退回第 version 版的表结构（之后才有的列随之没了），asOld 把内容改成那一版会写的样子（没有要改的给 nil）。
// 原来的 db 关掉，不能再用；仓库由调用方自己接
func UpgradeFrom(t testing.TB, db *database.DB, version int64, asOld func(conn *sql.DB)) *database.DB {
	t.Helper()
	var seq int
	var name, path string
	if err := db.Conn.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &path); err != nil {
		t.Fatalf("读库文件路径：%v", err)
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, db.Conn, schema.FS, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(context.Background(), version); err != nil {
		t.Fatalf("退回第 %d 版：%v", version, err)
	}
	if asOld != nil {
		asOld(db.Conn)
	}
	if err := db.Conn.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := database.NewDatabase(database.Config{Type: "sqlite", Path: path}, sqlite.NewDialect())
	if err != nil {
		t.Fatalf("从第 %d 版升级：%v", version, err)
	}
	t.Cleanup(func() { _ = upgraded.Conn.Close() })
	return upgraded
}
