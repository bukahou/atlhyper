package query

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"sync"
	"testing"

	"AtlHyper/atlhyper_station/sdk"
)

// sqlCapture 记下每条查询的文本，结果一律为空（只看查询怎么写）
type sqlCapture struct {
	sdk.ClickHouseClient
	db      *sql.DB
	mu      sync.Mutex
	queries []string
}

func newSQLCapture(t *testing.T) *sqlCapture {
	t.Helper()
	return &sqlCapture{db: sqliteDB(t)}
}

func (c *sqlCapture) record(q string) {
	c.mu.Lock()
	c.queries = append(c.queries, q)
	c.mu.Unlock()
}

func (c *sqlCapture) Query(ctx context.Context, q string, args ...any) (sdk.Rows, error) {
	c.record(q)
	return c.db.QueryContext(ctx, "SELECT 1 WHERE 0")
}

func (c *sqlCapture) QueryRow(ctx context.Context, q string, args ...any) sdk.Row {
	c.record(q)
	return c.db.QueryRowContext(ctx, "SELECT 1 WHERE 0")
}

// namedParameter 驱动照这个认「带名字的参数」（{名字:类型}）：同一行里花括号中间有冒号就算，正则里的 {1,14} 也会撞上
var namedParameter = regexp.MustCompile("{.+:.+}")

// refusedByDriver 真的驱动会拒绝的查询：认成了带名字的参数，而给的是按次序的参数。假的客户端都过一遍它
func refusedByDriver(query string, args []any) error {
	if len(args) == 0 {
		return nil
	}
	if found := namedParameter.FindString(query); found != "" {
		return fmt.Errorf("驱动会把花括号当成带名字的参数，整条查询失败：%s", found)
	}
	return nil
}

// argCapture 记下查询文本与参数
type argCapture struct {
	*sqlCapture
	args [][]any
}

func (c *argCapture) Query(ctx context.Context, q string, args ...any) (sdk.Rows, error) {
	c.args = append(c.args, args)
	return c.sqlCapture.Query(ctx, q, args...)
}
