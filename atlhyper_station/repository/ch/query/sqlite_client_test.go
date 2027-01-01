package query

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"AtlHyper/atlhyper_station/sdk"

	_ "modernc.org/sqlite"
)

// cannedClient 按查询文本给出事先在 SQLite 上备好的结果，并记下每条查询收到的参数。
// ClickHouse 方言在 SQLite 上跑不了，这里验证的是读取与组装；没备结果的查询按失败处理
type cannedClient struct {
	sdk.ClickHouseClient
	db     *sql.DB
	canned map[string]string // ClickHouse 查询 → 代替它在 SQLite 上执行的查询
	args   map[string][]any
}

func (c *cannedClient) standIn(query string, args []any) (string, error) {
	if c.args == nil {
		c.args = map[string][]any{}
	}
	c.args[query] = args
	standIn, ok := c.canned[query]
	if !ok {
		return "", fmt.Errorf("没有备好结果的查询:\n%s", query)
	}
	return standIn, nil
}

func (c *cannedClient) Query(ctx context.Context, query string, args ...any) (sdk.Rows, error) {
	if err := refusedByDriver(query, args); err != nil {
		return nil, err
	}
	standIn, err := c.standIn(query, args)
	if err != nil {
		return nil, err
	}
	rows, err := c.db.QueryContext(ctx, standIn)
	return withArrays{Rows: rows}, err
}

// withArrays SQLite 没有数组列：数组的几列由 arrays 依次给（没给的留空），其余照读
type withArrays struct {
	sdk.Rows
	arrays [][]uint64
}

func (r withArrays) Scan(dest ...any) error {
	var plain []any
	n := 0
	for _, d := range dest {
		if list, ok := d.(*[]uint64); ok {
			if n < len(r.arrays) {
				*list = r.arrays[n]
			}
			n++
			continue
		}
		if _, ok := d.(*[]string); ok { // 一串名字的留空
			continue
		}
		plain = append(plain, d)
	}
	return r.Rows.Scan(plain...)
}

func (c *cannedClient) QueryRow(ctx context.Context, query string, args ...any) sdk.Row {
	standIn, err := c.standIn(query, args)
	if err != nil {
		standIn = `SELECT 1 WHERE 0` // Scan 时得到 sql.ErrNoRows
	}
	return c.db.QueryRowContext(ctx, standIn)
}

// sqliteDB 用来造 *sql.Rows：ClickHouseClient 返回的就是它，没法直接伪造
func sqliteDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "rows.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func mustExec(t *testing.T, db *sql.DB, stmt string) {
	t.Helper()
	if _, err := db.Exec(stmt); err != nil {
		t.Fatalf("%s: %v", stmt, err)
	}
}
