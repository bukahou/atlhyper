package actions

import (
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/databasetest"
	"AtlHyper/atlhyper_master/store/database/repo"
)

// dbForTest 每个测试一份迁移好的空库（整个测试进程只真跑一次迁移，见 sqlitetest）
func dbForTest(t *testing.T) *database.DB {
	t.Helper()
	db := databasetest.Open(t)
	repo.Init(db, db.Engine.Dialect())
	return db
}
