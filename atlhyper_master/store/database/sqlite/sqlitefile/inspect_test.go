package sqlitefile

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database/sqlite"
)

func TestInspectStandalone(t *testing.T) {
	ctx := context.Background()
	dir := newPair(t)
	out, err := copyPair(t, copier{now: time.Now}, dir)
	if err != nil {
		t.Fatal(err)
	}
	good := mainPath(out)
	want, err := sqlite.NewDialect().SchemaVersion(openShared(t, mainPath(dir)))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("完好的读得出版本，目录只读也行，旁边不留文件", func(t *testing.T) {
		if err := os.Chmod(out, 0o500); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(out, 0o700)
		got, err := InspectStandalone(ctx, good)
		if err != nil || got != want {
			t.Errorf("版本 = %d（err=%v），want %d", got, err, want)
		}
		if entries, _ := os.ReadDir(out); len(entries) != 2 {
			t.Errorf("目录里多了文件：%v", entries)
		}
	})

	content, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	damaged := func(name string, change func([]byte) []byte) {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "x.db")
			if err := os.WriteFile(path, change(append([]byte(nil), content...)), 0o600); err != nil {
				t.Fatal(err)
			}
			if version, err := InspectStandalone(ctx, path); !errors.Is(err, ErrDamaged) {
				t.Errorf("版本 = %d，err = %v，want ErrDamaged", version, err)
			}
		})
	}
	damaged("不是 SQLite 库", func([]byte) []byte {
		return []byte("不是库文件，只是一段文字，长度凑够一百字节以上才会读到文件头，所以这里多写一些字凑数")
	})
	damaged("空文件", func([]byte) []byte { return nil })
	damaged("截掉后一半", func(b []byte) []byte { return b[:len(b)/2] })
	damaged("中间一段被抹掉", func(b []byte) []byte {
		clear(b[len(b)/4 : len(b)/2])
		return b
	})

	t.Run("没有表结构版本表的库", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "other.db")
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		mustExec(t, db, `CREATE TABLE other (id INTEGER PRIMARY KEY)`)
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := InspectStandalone(ctx, path); !errors.Is(err, ErrDamaged) {
			t.Errorf("err = %v，want ErrDamaged", err)
		}
	})
}

// 磁盘满按 SQLite 的结果码认（用页数上限造一次真实的「写不下」）
func TestIsDiskFull(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "small.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	mustExec(t, db, `CREATE TABLE t (body BLOB)`)
	mustExec(t, db, `PRAGMA max_page_count = 4`)
	_, err = db.Exec(`INSERT INTO t (body) VALUES (randomblob(100000))`)
	if err == nil || !IsDiskFull(err) {
		t.Errorf("IsDiskFull(%v) 应为真", err)
	}
	if _, err := db.Exec(`SELECT nope`); err == nil || IsDiskFull(err) {
		t.Errorf("IsDiskFull(%v) 应为假", err)
	}
}
