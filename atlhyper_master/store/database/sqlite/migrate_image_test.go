package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master/store/database/sqlite/schema"
)

// 迁移测试要的「第 N 版的已有库」：整个测试进程从空库起一版一版真迁一遍，每到一版把库文件的内容存一份；
// 各测试拿一份写进自己的临时目录，再从那一版真往后迁。只省掉各测试自己「空库 → 第 N 版」那一段重复的，
// 「第 N 版 → 最新」与空库整个迁一遍（TestMigrate_FreshDatabase、TestMigrate_Idempotent）照旧真跑；
// 存的这一份与直接迁到那一版的一样，由 TestSchemaImage_SameAsDirectMigration 核对。
//
// -race 下 SQLite（纯 Go 实现）慢几十倍，一次全部迁移要一秒多，而这个包要迁一百多次

var schemaImages struct {
	once      sync.Once
	byVersion map[int64][]byte
	err       error
}

// schemaImageAt 迁到第 version 版的空库文件的内容；⛔ 调用方不改它（各测试共用）
func schemaImageAt(t *testing.T, version int64) []byte {
	t.Helper()
	schemaImages.once.Do(func() { schemaImages.byVersion, schemaImages.err = buildSchemaImages() })
	if schemaImages.err != nil {
		t.Fatalf("准备各版本的库: %v", schemaImages.err)
	}
	image, ok := schemaImages.byVersion[version]
	if !ok {
		t.Fatalf("没有第 %d 版的迁移", version)
	}
	return image
}

func buildSchemaImages() (images map[int64][]byte, err error) {
	dir, err := os.MkdirTemp("", "schema-images-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "image.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		return nil, err
	}
	images = map[int64][]byte{}
	for _, src := range p.ListSources() {
		if _, err := p.UpTo(context.Background(), src.Version); err != nil {
			return nil, fmt.Errorf("迁到第 %d 版: %w", src.Version, err)
		}
		// 日志模式是默认的 DELETE：提交后主文件就是完整的库，没有别的文件要并回来
		if images[src.Version], err = os.ReadFile(path); err != nil {
			return nil, err
		}
	}
	return images, nil
}

// openTestDBAt 第 version 版的空库（表结构与版本表都停在那一版，没有种子数据），放在这个测试自己的临时目录里
func openTestDBAt(t *testing.T, version int64) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "master.db")
	writeSchemaImage(t, path, version)
	return openTestDBFile(t, path)
}

func writeSchemaImage(t *testing.T, path string, version int64) {
	t.Helper()
	if err := os.WriteFile(path, schemaImageAt(t, version), 0o600); err != nil {
		t.Fatal(err)
	}
}

// openLatestTestDB 迁到最新、种子补齐的库：不验证迁移本身、只要一个能用的库时用
func openLatestTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db := openTestDBAt(t, latestVersion(t))
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// migrateTo 从现在的版本真迁到第 version 版（不到最新）
func migrateTo(t *testing.T, db *sql.DB, version int64) {
	t.Helper()
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(context.Background(), version); err != nil {
		t.Fatalf("迁到第 %d 版: %v", version, err)
	}
}

// migrateDownTo 退回第 version 版
func migrateDownTo(t *testing.T, db *sql.DB, version int64) {
	t.Helper()
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(context.Background(), version); err != nil {
		t.Fatalf("退回第 %d 版: %v", version, err)
	}
}

// 存的每一版都停在那一版、文件完好；挑几版与「空库一次直接迁到那一版」的逐项比：表结构、每张表的每一行、库的设置都一样
func TestSchemaImage_SameAsDirectMigration(t *testing.T) {
	if withoutRace.Rerun(t, "TestSchemaImage_SameAsDirectMigration") {
		return
	}
	t.Parallel()
	versions := schemaVersions(t)
	latest, previous := versions[len(versions)-1], versions[len(versions)-2]
	for _, v := range versions {
		db := openTestDBAt(t, v)
		if got := schemaVersion(t, db); got != v {
			t.Errorf("第 %d 版那一份停在第 %d 版", v, got)
		}
		if got := scalar(t, db, "PRAGMA integrity_check"); got != "ok" {
			t.Errorf("第 %d 版那一份：%s", v, got)
		}
		_ = db.Close()
	}
	for _, v := range []int64{1, versions[len(versions)/2], previous, latest} {
		t.Run(fmt.Sprintf("v%d", v), func(t *testing.T) {
			t.Parallel()
			direct := openTestDB(t)
			migrateTo(t, direct, v)
			want, got := dumpDatabase(t, direct), dumpDatabase(t, openTestDBAt(t, v))
			if len(want) < 20 {
				t.Fatalf("只列出 %d 项，列的办法可能失效了", len(want))
			}
			if !slices.Equal(got, want) {
				t.Errorf("与直接迁到第 %d 版的不一样：\n只在存的那份里：%v\n只在直接迁的里：%v", v, missingFrom(want, got), missingFrom(got, want))
			}
		})
	}
	// 阳性对照：差一版就比得出来
	if slices.Equal(dumpDatabase(t, openTestDBAt(t, latest)), dumpDatabase(t, openTestDBAt(t, previous))) {
		t.Error("差一版应比得出不同")
	}
}

func missingFrom(have, items []string) []string {
	return slices.DeleteFunc(slices.Clone(items), func(s string) bool { return slices.Contains(have, s) })
}

// dumpDatabase 库里的一切按行列出、排好序：库的设置、每个表 / 索引 / 触发器的建法、每张表的每一行（版本表的执行时刻除外）
func dumpDatabase(t *testing.T, db *sql.DB) []string {
	t.Helper()
	var out []string
	for _, pragma := range []string{"journal_mode", "page_size", "encoding", "auto_vacuum", "user_version", "application_id"} {
		out = append(out, "pragma "+pragma+" = "+scalar(t, db, "PRAGMA "+pragma))
	}
	for _, row := range dumpRows(t, db, `SELECT type, name, tbl_name, sql FROM sqlite_master`) {
		out = append(out, "schema "+row)
	}
	var tables []string
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	_ = rows.Close()
	for _, name := range tables {
		query := `SELECT * FROM "` + name + `"`
		if name == "goose_db_version" {
			query = `SELECT id, version_id, is_applied FROM goose_db_version`
		}
		for _, row := range dumpRows(t, db, query) {
			out = append(out, "row "+name+" "+row)
		}
	}
	slices.Sort(out)
	return out
}

func dumpRows(t *testing.T, db *sql.DB, query string) []string {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for rows.Next() {
		cells, ptrs := make([]any, len(cols)), make([]any, len(cols))
		for i := range cells {
			ptrs[i] = &cells[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		parts := make([]string, len(cols))
		for i, c := range cols {
			parts[i] = fmt.Sprintf("%s=%v", c, cells[i])
		}
		out = append(out, strings.Join(parts, " | "))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
