package mysql

import (
	"database/sql"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master/store/recurjournal"
)

// columnList 「表.列」一列一行；query 给两列：表、列
func columnList(t *testing.T, db *sql.DB, query string) []string {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(table, "idp_") || table == "goose_db_version" || table == "sqlite_sequence" {
			continue // 身份内核的由它自己核对
		}
		out = append(out, table+"."+column)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

// onlyHere MySQL 多出来的列：算出来的那几列 information_schema 里认得出，不用写在这里
var onlyHere = []string{"pending_recurrences.recorded", "write_turns.what", "write_turns.taken"}

// 两边的表与列一样：给 SQLite 加了表或列、忘了给 MySQL 加的，在这里红
func TestSchema_SameColumnsAsSQLite(t *testing.T) {
	_, db := openEmpty(t)
	if err := migrate(db.DB); err != nil {
		t.Fatal(err)
	}
	const sqliteColumns = `SELECT m.name, c.name FROM sqlite_master m JOIN pragma_table_info(m.name) c WHERE m.type = 'table'`
	main := sqlitetest.Open(t)
	journal, _, err := main.Engine.OpenRecurrenceJournal(main)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	journalFile, err := sql.Open("sqlite", recurjournal.PathBeside(main.Path))
	if err != nil {
		t.Fatal(err)
	}
	defer journalFile.Close()
	want := append(columnList(t, main.Conn, sqliteColumns), columnList(t, journalFile, sqliteColumns)...)
	got := columnList(t, db.DB, `SELECT table_name, column_name FROM information_schema.columns WHERE table_schema = DATABASE() AND extra NOT LIKE '%VIRTUAL GENERATED%'`)
	if len(want) < 700 {
		t.Fatalf("SQLite 只读出 %d 列", len(want))
	}
	for _, c := range want {
		if !slices.Contains(got, c) {
			t.Errorf("SQLite 有、MySQL 没有：%s", c)
		}
	}
	for _, c := range got {
		if !slices.Contains(want, c) && !slices.Contains(onlyHere, c) {
			t.Errorf("MySQL 有、SQLite 没有：%s", c)
		}
	}
}
