package actions

import (
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
)

// dbForTest 每个测试一份迁移好的空库（整个测试进程只真跑一次迁移，见 sqlitetest）
func dbForTest(t *testing.T) *database.DB {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	return db
}
