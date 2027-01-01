package querytest

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"AtlHyper/atlhyper_station/sdk"

	_ "modernc.org/sqlite"
)

// CannedClient 按查询文本给出事先在 SQLite 上备好的结果，并记下每条查询收到的参数。
// ClickHouse 方言在 SQLite 上跑不了，这里验证的是读取与组装；没备结果的查询按失败处理
type CannedClient struct {
	sdk.ClickHouseClient
	Db     *sql.DB
	Canned map[string]string // ClickHouse 查询 → 代替它在 SQLite 上执行的查询
	Args   map[string][]any
}

func (c *CannedClient) standIn(query string, args []any) (string, error) {
	if c.Args == nil {
		c.Args = map[string][]any{}
	}
	c.Args[query] = args
	standIn, ok := c.Canned[query]
	if !ok {
		return "", fmt.Errorf("没有备好结果的查询:\n%s", query)
	}
	return standIn, nil
}

func (c *CannedClient) Query(ctx context.Context, query string, args ...any) (sdk.Rows, error) {
	if err := refusedByDriver(query, args); err != nil {
		return nil, err
	}
	standIn, err := c.standIn(query, args)
	if err != nil {
		return nil, err
	}
	rows, err := c.Db.QueryContext(ctx, standIn)
	return WithArrays{Rows: rows}, err
}

// WithArrays SQLite 没有数组列：数组的几列由 arrays 依次给（没给的留空），其余照读
type WithArrays struct {
	sdk.Rows
	Arrays [][]uint64
}

func (r WithArrays) Scan(dest ...any) error {
	var plain []any
	n := 0
	for _, d := range dest {
		if list, ok := d.(*[]uint64); ok {
			if n < len(r.Arrays) {
				*list = r.Arrays[n]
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

func (c *CannedClient) QueryRow(ctx context.Context, query string, args ...any) sdk.Row {
	standIn, err := c.standIn(query, args)
	if err != nil {
		standIn = `SELECT 1 WHERE 0` // Scan 时得到 sql.ErrNoRows
	}
	return c.Db.QueryRowContext(ctx, standIn)
}

// SqliteDB 用来造 *sql.Rows：ClickHouseClient 返回的就是它，没法直接伪造
func SqliteDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "rows.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func MustExec(t *testing.T, db *sql.DB, stmt string) {
	t.Helper()
	if _, err := db.Exec(stmt); err != nil {
		t.Fatalf("%s: %v", stmt, err)
	}
}
