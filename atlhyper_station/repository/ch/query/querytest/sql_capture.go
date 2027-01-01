package querytest

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"sync"
	"testing"

	"AtlHyper/atlhyper_station/sdk"
)

// SQLCapture 记下每条查询的文本，结果一律为空（只看查询怎么写）
type SQLCapture struct {
	sdk.ClickHouseClient
	db      *sql.DB
	mu      sync.Mutex
	Queries []string
}

func NewSQLCapture(t *testing.T) *SQLCapture {
	t.Helper()
	return &SQLCapture{db: SqliteDB(t)}
}

func (c *SQLCapture) record(q string) {
	c.mu.Lock()
	c.Queries = append(c.Queries, q)
	c.mu.Unlock()
}

func (c *SQLCapture) Query(ctx context.Context, q string, args ...any) (sdk.Rows, error) {
	c.record(q)
	return c.db.QueryContext(ctx, "SELECT 1 WHERE 0")
}

func (c *SQLCapture) QueryRow(ctx context.Context, q string, args ...any) sdk.Row {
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

// ArgCapture 记下查询文本与参数
type ArgCapture struct {
	*SQLCapture
	Args [][]any
}

func (c *ArgCapture) Query(ctx context.Context, q string, args ...any) (sdk.Rows, error) {
	c.Args = append(c.Args, args)
	return c.SQLCapture.Query(ctx, q, args...)
}
