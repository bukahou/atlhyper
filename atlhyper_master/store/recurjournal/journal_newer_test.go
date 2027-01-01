package recurjournal

import (
	"errors"
	"path/filepath"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
)

// 日志库被更新的版本升级过（版本表里有这版代码不认得的迁移）：打开失败，带两边的版本
func TestOpen_JournalNewerThanCodeRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	j, err := OpenRecurrenceJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	known := schemaVersion(t, j)
	if _, err := j.conn.Exec(`INSERT INTO goose_db_version (version_id, is_applied) VALUES (?, 1)`, known+1); err != nil {
		t.Fatal(err)
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}

	j, err = OpenRecurrenceJournal(path)
	if err == nil {
		_ = j.Close()
		t.Fatal("日志库比代码新时应打开失败")
	}
	var newer *database.SchemaNewerThanCodeError
	if !errors.Is(err, database.ErrSchemaNewerThanCode) || !errors.As(err, &newer) {
		t.Fatalf("应是「库比代码新」：%v", err)
	}
	if newer.DatabaseVersion != known+1 || newer.CodeVersion != known {
		t.Errorf("版本：库 %d、代码 %d", newer.DatabaseVersion, newer.CodeVersion)
	}
}
