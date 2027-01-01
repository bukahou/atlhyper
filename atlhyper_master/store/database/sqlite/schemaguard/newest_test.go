package schemaguard_test

import (
	"path/filepath"
	"testing"
	"testing/fstest"

	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/schemaguard"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqliteconn"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master/store/recurjournal"
)

// 从文件名算出的最新版本 = 真跑完全部迁移之后库里记的版本
func TestCodeSchemaVersion_MatchesMigratedDatabase(t *testing.T) {
	db := sqlitetest.Open(t)
	if want, err := sqlite.CodeSchemaVersion(); err != nil || db.SchemaVersion != want {
		t.Errorf("主库迁移后是 %d，从文件名算出 %d（err=%v）", db.SchemaVersion, want, err)
	}

	path := filepath.Join(t.TempDir(), recurjournal.FileName)
	journal, err := recurjournal.OpenRecurrenceJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	conn, err := sqliteconn.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var got int64
	if err := conn.QueryRow(`SELECT max(version_id) FROM goose_db_version`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want, err := recurjournal.CodeSchemaVersion(); err != nil || got != want {
		t.Errorf("复发日志库迁移后是 %d，从文件名算出 %d（err=%v）", got, want, err)
	}
}

func TestNewestMigration_BadInput(t *testing.T) {
	if _, err := schemaguard.NewestMigration(fstest.MapFS{}); err == nil {
		t.Error("一个迁移都没有时应报错")
	}
	if _, err := schemaguard.NewestMigration(fstest.MapFS{"abc.sql": {}}); err == nil {
		t.Error("文件名没有编号时应报错")
	}
	got, err := schemaguard.NewestMigration(fstest.MapFS{"00002_b.sql": {}, "00010_c.sql": {}, "00001_a.sql": {}})
	if err != nil || got != 10 {
		t.Errorf("= %d（err=%v），want 10", got, err)
	}
}
