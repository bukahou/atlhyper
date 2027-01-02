package mysql

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/database/mysql/schema"
)

var (
	tableBody  = regexp.MustCompile("(?s)CREATE TABLE IF NOT EXISTS (\\w+) \\((.*?)\\n\\) ENGINE")
	columnLine = regexp.MustCompile("(?m)^  `?([a-z_0-9]+)`? [A-Z]+.*$")
	insertInto = regexp.MustCompile("(?s)(?:INSERT|REPLACE)\\s+INTO\\s+(\\w+)\\s*\\((.*?)\\)")
)

// columnsToGive 每张表里写一行时必须给的列：不许空、又没有默认值
func columnsToGive(t *testing.T) map[string][]string {
	t.Helper()
	raw, err := schema.FS.ReadFile("00001_main.sql")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, table := range tableBody.FindAllStringSubmatch(string(raw), -1) {
		out[table[1]] = nil
		for _, column := range columnLine.FindAllStringSubmatch(table[2], -1) {
			line := column[0]
			if strings.Contains(line, "NOT NULL") && !strings.Contains(line, "DEFAULT") && !strings.Contains(line, "AUTO_INCREMENT") {
				out[table[1]] = append(out[table[1]], column[1])
			}
		}
	}
	return out
}

// 大段文字的列没有默认值（TiDB 不认）：写入的语句漏了哪一列，到真的库上才报错，在这里先查
func TestStatements_GiveEveryColumn(t *testing.T) {
	tables, checked := columnsToGive(t), 0
	if len(tables) < 80 || !slices.Contains(tables["machines"], "installed") {
		t.Fatalf("表结构里只读出 %d 张表，machines 要给的是 %v", len(tables), tables["machines"])
	}
	for _, s := range writtenStatements() {
		into := insertInto.FindStringSubmatch(s.query)
		if into == nil {
			continue
		}
		must, known := tables[into[1]]
		if !known {
			t.Errorf("%s：表结构里没有 %s", s.name, into[1])
		}
		checked++
		var given []string
		for column := range strings.SplitSeq(into[2], ",") {
			given = append(given, strings.Trim(strings.TrimSpace(column), "`"))
		}
		for _, column := range must {
			if !slices.Contains(given, column) {
				t.Errorf("%s 写 %s 时没有给 %s，它不许空、也没有默认值", s.name, into[1], column)
			}
		}
	}
	if checked < 75 {
		t.Errorf("只查了 %d 句写入", checked)
	}
}
