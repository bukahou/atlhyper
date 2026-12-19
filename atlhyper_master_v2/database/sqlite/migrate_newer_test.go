package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/sqlite/schema"
)

// markAppliedVersion 在 goose 的版本表里记一条已执行的 version（模拟更新的版本跑过的迁移）
func markAppliedVersion(t *testing.T, path string, version int64) {
	t.Helper()
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Exec(`INSERT INTO goose_db_version (version_id, is_applied) VALUES (?, 1)`, version); err != nil {
		t.Fatal(err)
	}
}

func openMasterDB(path string) (*database.DB, error) {
	return database.NewDatabase(database.Config{Type: "sqlite", Path: path}, NewDialect())
}

// 库被更新的版本升级过（版本表里有这版代码不认得的迁移）、又换回这版镜像：启动失败，不照常起来按旧规则写新表
func TestNewDatabase_DatabaseNewerThanCodeRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "master.db")
	db, err := openMasterDB(path)
	if err != nil {
		t.Fatal(err)
	}
	known := db.SchemaVersion
	if known != latestVersion(t) {
		t.Fatalf("新库应迁移到最新：%d vs %d", known, latestVersion(t))
	}
	if err := db.Conn.Close(); err != nil {
		t.Fatal(err)
	}
	markAppliedVersion(t, path, known+1)

	db, err = openMasterDB(path)
	if err == nil {
		_ = db.Conn.Close()
		t.Fatal("库比代码新时应启动失败")
	}
	if !errors.Is(err, database.ErrSchemaNewerThanCode) {
		t.Fatalf("应是「库比代码新」：%v", err)
	}
	var newer *database.SchemaNewerThanCodeError
	if !errors.As(err, &newer) {
		t.Fatalf("应带两边的版本：%v", err)
	}
	if newer.DatabaseVersion != known+1 || newer.CodeVersion != known {
		t.Errorf("版本：库 %d、代码 %d", newer.DatabaseVersion, newer.CodeVersion)
	}
}

// 对照：库版本与代码相同、或更低（升级）时照常打开，版本到最新
func TestNewDatabase_SameOrOlderVersionOpens(t *testing.T) {
	latest := latestVersion(t)
	cases := []struct {
		name string
		prep func(t *testing.T, path string)
	}{
		{"相同", func(t *testing.T, path string) {
			db, err := openMasterDB(path)
			if err != nil {
				t.Fatal(err)
			}
			_ = db.Conn.Close()
		}},
		{"更低", func(t *testing.T, path string) {
			conn, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			p, err := goose.NewProvider(goose.DialectSQLite3, conn, schema.FS)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := p.UpTo(context.Background(), latest-1); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "master.db")
			tc.prep(t, path)
			db, err := openMasterDB(path)
			if err != nil {
				t.Fatalf("应照常打开：%v", err)
			}
			defer db.Conn.Close()
			if db.SchemaVersion != latest {
				t.Errorf("版本到最新：%d vs %d", db.SchemaVersion, latest)
			}
		})
	}
}
