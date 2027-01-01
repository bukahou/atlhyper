package sqlite

import (
	"database/sql"
	"flag"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/goldenfile"
	"AtlHyper/atlhyper_master_v2/database/sqlite/recurjournal"
)

var updateSchema = flag.Bool("update-schema", false, "按现在的代码重写 testdata/schema.golden")

// 空库升到最新之后的整份结构（主库，与它旁边的复发日志库）与对照文件逐行相同：每张表的每一列与约束、每个索引、触发器各一行，
// 迁移里改了什么、别处改动顺带改了什么，在差异里看得见。主键与 UNIQUE 自己带出来的索引不另列
func TestSchema_SameAsRecorded(t *testing.T) {
	t.Parallel()
	journalPath := filepath.Join(t.TempDir(), "recur.db")
	journal, err := recurjournal.OpenRecurrenceJournal(journalPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	got := schemaText(t, "主库", openLatestTestDB(t)) + "\n" + schemaText(t, "复发日志库", openTestDBFile(t, journalPath))
	goldenfile.Check(t, "testdata/schema.golden", got, *updateSchema, "go test . -run TestSchema_SameAsRecorded -update-schema")
}

func schemaText(t *testing.T, name string, db *sql.DB) string {
	t.Helper()
	out := []string{fmt.Sprintf("# %s，第 %d 版", name, schemaVersion(t, db))}
	rows, err := db.Query(`SELECT type, name, sql FROM sqlite_master WHERE sql IS NOT NULL ORDER BY type = 'table' DESC, type, name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	tables := map[string][]string{}
	for rows.Next() {
		var kind, object, statement string
		if err := rows.Scan(&kind, &object, &statement); err != nil {
			t.Fatal(err)
		}
		if kind != "table" {
			out = append(out, oneLine(withoutComments(statement)))
			continue
		}
		parts, options := tableParts(statement)
		for _, part := range parts {
			out = append(out, fmt.Sprintf("table %s: %s", object, part))
		}
		if options != "" {
			out = append(out, fmt.Sprintf("table %s（选项）: %s", object, options))
		}
		tables[object] = parts
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	// 拆得对不对：库自己认的每一列，都要有一行是它
	for table, parts := range tables {
		for _, column := range tableColumns(t, db, table) {
			if !slices.ContainsFunc(parts, func(p string) bool { return strings.Trim(strings.Fields(p)[0], "\"`[]") == column }) {
				t.Errorf("表 %s 有 %s 这一列，拆出来的里面没有：%q", table, column, parts)
			}
		}
	}
	return strings.Join(out, "\n") + "\n"
}

func tableColumns(t *testing.T, db *sql.DB, table string) []string {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		out = append(out, name)
	}
	if len(out) == 0 {
		t.Errorf("表 %s 一列都没有读到", table)
	}
	return out
}

// tableParts 把 CREATE TABLE 拆成每一列、每个约束各一段（次序照原来的），与括号后面的选项。
// 括号里面、引号里面的逗号不拆；注释去掉，空白并成一个
func tableParts(statement string) (parts []string, options string) {
	text := withoutComments(statement)
	open := strings.IndexByte(text, '(')
	depth, from, quote := 0, open+1, byte(0)
	for i := open; i >= 0 && i < len(text); i++ {
		c := text[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"' || c == '`':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			if depth--; depth == 0 {
				return append(parts, oneLine(text[from:i])), oneLine(text[i+1:])
			}
		case c == ',' && depth == 1:
			parts, from = append(parts, oneLine(text[from:i])), i+1
		}
	}
	return parts, options
}

// withoutComments 去掉 -- 与 /* */ 注释（引号里的不算）
func withoutComments(text string) string {
	var out strings.Builder
	quote := byte(0)
	for i := 0; i < len(text); i++ {
		switch {
		case quote != 0:
			if text[i] == quote {
				quote = 0
			}
		case strings.HasPrefix(text[i:], "--"):
			if end := strings.IndexByte(text[i:], '\n'); end >= 0 {
				i += end
			} else {
				i = len(text)
			}
			out.WriteByte('\n')
			continue
		case strings.HasPrefix(text[i:], "/*"):
			if end := strings.Index(text[i:], "*/"); end >= 0 {
				i += end + 1
			} else {
				i = len(text)
			}
			out.WriteByte(' ')
			continue
		case text[i] == '\'' || text[i] == '"' || text[i] == '`':
			quote = text[i]
		}
		out.WriteByte(text[i])
	}
	return out.String()
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

func TestTableParts(t *testing.T) {
	parts, options := tableParts("CREATE TABLE \"x\" (\n  id INTEGER PRIMARY KEY, -- 编号, 自增\n  kind TEXT NOT NULL DEFAULT 'a,b(' CHECK (kind IN ('a,b(', 'c')), /* 两种, 都有 */\n  ref TEXT REFERENCES y(id) ON DELETE CASCADE\n, added TEXT, UNIQUE (kind, ref)) WITHOUT  ROWID")
	want := []string{"id INTEGER PRIMARY KEY", "kind TEXT NOT NULL DEFAULT 'a,b(' CHECK (kind IN ('a,b(', 'c'))", "ref TEXT REFERENCES y(id) ON DELETE CASCADE", "added TEXT", "UNIQUE (kind, ref)"}
	if !slices.Equal(parts, want) || options != "WITHOUT ROWID" {
		t.Errorf("拆成了 %q，选项 %q", parts, options)
	}
}
