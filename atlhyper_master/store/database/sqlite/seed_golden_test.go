package sqlite

import (
	"database/sql"
	"flag"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/goldenfile"
)

var updateSeed = flag.Bool("update-seed", false, "按现在的代码重写 testdata/seed.golden")

// writtenAt 种子写进去的时刻：UTC、秒精度
var writtenAt = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$`)

// 空库升到最新之后，每张表里有的每一行（除了迁移的版本表）与对照文件逐行相同；写进去的时刻只核对格式
func TestSeed_SameAsRecorded(t *testing.T) {
	t.Parallel()
	db := openLatestTestDB(t)
	goldenfile.Check(t, "testdata/seed.golden", seedText(t, db), *updateSeed, "go test . -run TestSeed_SameAsRecorded -update-seed")
	// 再补一遍：一行不多、一行不改
	if err := fillSeeds(db); err != nil {
		t.Fatal(err)
	}
	goldenfile.Check(t, "testdata/seed.golden", seedText(t, db), false, "")
}

func seedText(t *testing.T, db *sql.DB) string {
	t.Helper()
	tables, err := selectTexts(db, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'goose_db_version' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, table := range tables {
		lines, err := selectTexts(db, `SELECT * FROM "`+table[0]+`" ORDER BY rowid`)
		if err != nil {
			t.Fatalf("%s：%v", table[0], err)
		}
		for _, line := range lines {
			for i, value := range line {
				if writtenAt.MatchString(value) {
					line[i] = "（时刻）"
				}
			}
			out = append(out, table[0]+": "+strings.Join(line, " | "))
		}
	}
	return strings.Join(out, "\n") + "\n"
}

// selectTexts 每一行的每一列写成文字；NULL 写成 NULL
func selectTexts(db *sql.DB, query string) ([][]string, error) {
	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out [][]string
	for rows.Next() {
		values, targets := make([]any, len(columns)), make([]any, len(columns))
		for i := range values {
			targets[i] = &values[i]
		}
		if err := rows.Scan(targets...); err != nil {
			return nil, err
		}
		line := make([]string, len(columns))
		for i, v := range values {
			if line[i] = fmt.Sprint(v); v == nil {
				line[i] = "NULL"
			}
		}
		out = append(out, line)
	}
	return out, rows.Err()
}
