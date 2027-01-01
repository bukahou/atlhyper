package query

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_station/sdk"
)

// cannedRows 按查询里的一段文字给出准备好的行（列的类型与 ClickHouse 驱动给的相同，含数组列）
type cannedRows struct {
	byText map[string][][]any
	fail   error

	mu      sync.Mutex
	queries []string
	args    [][]any
}

func (c *cannedRows) Query(_ context.Context, q string, args ...any) (sdk.Rows, error) {
	if err := refusedByDriver(q, args); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.queries, c.args = append(c.queries, q), append(c.args, args)
	if c.fail != nil {
		return nil, c.fail
	}
	var matched []string
	for text := range c.byText {
		if strings.Contains(q, text) {
			matched = append(matched, text)
		}
	}
	switch len(matched) {
	case 0:
		return &rowSet{}, nil
	case 1:
		return &rowSet{rows: c.byText[matched[0]]}, nil
	default: // 遍历 map 的先后是随机的：不挑一份，免得时好时坏
		return nil, fmt.Errorf("一条查询对上了 %d 份准备好的行：%q", len(matched), matched)
	}
}

func (c *cannedRows) QueryRow(context.Context, string, ...any) sdk.Row { return nil }

func (c *cannedRows) Ping(context.Context) error { return nil }

func (c *cannedRows) Close() error { return nil }

type rowSet struct {
	rows [][]any
	at   int
}

func (r *rowSet) Next() bool { r.at++; return r.at <= len(r.rows) }

func (r *rowSet) Err() error { return nil }

func (r *rowSet) Close() error { return nil }

func (r *rowSet) Scan(dest ...any) error {
	row := r.rows[r.at-1]
	if len(row) != len(dest) {
		return fmt.Errorf("%d 列，要读 %d 列", len(row), len(dest))
	}
	for i, d := range dest {
		to, from := reflect.ValueOf(d).Elem(), reflect.ValueOf(row[i])
		if !from.CanConvert(to.Type()) || from.Kind() == reflect.Slice != (to.Kind() == reflect.Slice) {
			return fmt.Errorf("第 %d 列：%T 读不进 %T", i, row[i], d)
		}
		to.Set(from.Convert(to.Type()))
	}
	return nil
}

var testHour = time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
