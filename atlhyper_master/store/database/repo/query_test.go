package repo

import (
	"context"
	"database/sql"
	"reflect"
	"testing"

	"AtlHyper/atlhyper_master/store/database/databasetest"
)

// 读多行的几种结果：没有行、正常、语句不对、第二行扫描不了、读到第二行时断开（abs 对最小的整数报溢出）
const (
	selectNone       = `SELECT n FROM (SELECT 1 AS n) numbers WHERE n > ?`
	selectTwo        = `SELECT n FROM (SELECT 1 AS n UNION ALL SELECT 2) numbers WHERE n < ?`
	selectInvalid    = `SELECT n FROM no_such_table WHERE n < ?`
	selectUnscanable = `SELECT n FROM (SELECT 1 AS n UNION ALL SELECT NULL) numbers WHERE n IS NULL OR n < ?`
	selectBroken     = `SELECT abs(n) FROM (SELECT 1 AS n UNION ALL SELECT -9223372036854775807 - 1) numbers WHERE n < ?`
)

func TestQueryRows_EmptyAndFailures(t *testing.T) {
	conn := databasetest.Open(t).Conn
	ctx := context.Background()
	scanKey := func(rows *sql.Rows) (int, bool, error) { return scanMember[int](rows) }
	for name, c := range map[string]struct {
		query      string
		rows       []int
		rowsOrNil  []int
		byKey      map[int]bool
		wantFailed bool
	}{
		"没有行":      {selectNone, []int{}, nil, map[int]bool{}, false},
		"两行":       {selectTwo, []int{1, 2}, []int{1, 2}, map[int]bool{1: true, 2: true}, false},
		"语句不对":     {selectInvalid, nil, nil, nil, true},
		"第二行扫描不了":  {selectUnscanable, nil, nil, nil, true},
		"读到第二行时断开": {selectBroken, []int{1}, []int{1}, map[int]bool{1: true}, true},
	} {
		t.Run(name, func(t *testing.T) {
			rows, err := queryRows(ctx, conn, scanValue[int], c.query, 9)
			if !reflect.DeepEqual(rows, c.rows) || (err != nil) != c.wantFailed {
				t.Errorf("queryRows：%#v %v", rows, err)
			}
			rows, err = queryRowsOrNil(ctx, conn, scanValue[int], c.query, 9)
			if !reflect.DeepEqual(rows, c.rowsOrNil) || (err != nil) != c.wantFailed {
				t.Errorf("queryRowsOrNil：%#v %v", rows, err)
			}
			byKey, err := queryMap(ctx, conn, scanKey, c.query, 9)
			if !reflect.DeepEqual(byKey, c.byKey) || (err != nil) != c.wantFailed {
				t.Errorf("queryMap：%#v %v", byKey, err)
			}
			if used := conn.Stats().InUse; used != 0 {
				t.Errorf("还有 %d 条连接没还回去", used)
			}
		})
	}
}

func TestQueryRow_FirstRowOnly(t *testing.T) {
	conn := databasetest.Open(t).Conn
	ctx := context.Background()
	pointer := func(rows *sql.Rows) (*int, error) {
		n, err := scanValue[int](rows)
		return &n, err
	}
	for name, c := range map[string]struct {
		query  string
		found  bool
		failed bool
	}{
		"没有行":      {selectNone, false, false},
		"只取第一行":    {selectTwo, true, false},
		"语句不对":     {selectInvalid, false, true},
		"第一行扫描不了":  {`SELECT NULL WHERE 1 < ?`, false, true},
		"读第一行时断开":  {`SELECT abs(-9223372036854775807 - 1) WHERE 1 < ?`, false, true},
		"第二行断开不碍事": {selectBroken, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			n, found, err := queryRow(ctx, conn, scanValue[int], c.query, 9)
			if found != c.found || (n == 1) != c.found || (err != nil) != c.failed {
				t.Errorf("queryRow：%d %v %v", n, found, err)
			}
			p, err := queryRowOrNil(ctx, conn, pointer, c.query, 9)
			if (err != nil) != c.failed || (c.found && (p == nil || *p != 1)) || (!c.found && !c.failed && p != nil) {
				t.Errorf("queryRowOrNil：%v %v", p, err)
			}
			if used := conn.Stats().InUse; used != 0 {
				t.Errorf("还有 %d 条连接没还回去", used)
			}
		})
	}
}

// 写语句在事务里也用同一份：撤销之后不留
func TestExecAffected_InTx(t *testing.T) {
	conn := databasetest.Open(t).Conn
	ctx := context.Background()
	if _, err := conn.Exec(`CREATE TABLE numbers (n INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	const add = `INSERT INTO numbers (n) VALUES (?), (?)`
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := execAffected(ctx, tx, add, 1, 2); n != 2 || err != nil {
		t.Errorf("事务里写两行：%d %v", n, err)
	}
	if n, err := countRows[int64](ctx, tx, `SELECT COUNT(*) FROM numbers`); n != 2 || err != nil {
		t.Errorf("事务里数：%d %v", n, err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if n, err := countRows[int](ctx, conn, `SELECT COUNT(*) FROM numbers`); n != 0 || err != nil {
		t.Errorf("撤销之后数：%d %v", n, err)
	}
	if _, err := conn.Exec(add, 1, 2); err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{true, false} {
		if changed, err := execChanged(ctx, conn, `DELETE FROM numbers WHERE n IN (?, ?)`, 1, 2); changed != want || err != nil {
			t.Errorf("有没有删掉：%v %v，应是 %v", changed, err, want)
		}
	}
	if changed, err := execChanged(ctx, conn, `DELETE FROM no_such_table`); changed || err == nil {
		t.Errorf("语句不对：%v %v", changed, err)
	}
}
