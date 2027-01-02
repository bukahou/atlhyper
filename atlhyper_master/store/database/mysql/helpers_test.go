package mysql

import (
	"database/sql"
	"testing"
)

// testDatabase 出错就停的几样
type testDatabase struct {
	*sql.DB
	t *testing.T
}

func (d *testDatabase) exec(statement string, args ...any) {
	d.t.Helper()
	if _, err := d.Exec(statement, args...); err != nil {
		d.t.Fatalf("%s: %v", statement, err)
	}
}

func (d *testDatabase) text(query string, args ...any) string {
	d.t.Helper()
	var out string
	if err := d.QueryRow(query, args...).Scan(&out); err != nil {
		d.t.Fatalf("%s: %v", query, err)
	}
	return out
}
