package querytest

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_station/sdk"
)

// CannedRows 按查询里的一段文字给出准备好的行（列的类型与 ClickHouse 驱动给的相同，含数组列）
type CannedRows struct {
	ByText map[string][][]any
	Fail   error

	mu      sync.Mutex
	Queries []string
	Args    [][]any
}

func (c *CannedRows) Query(_ context.Context, q string, args ...any) (sdk.Rows, error) {
	if err := refusedByDriver(q, args); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Queries, c.Args = append(c.Queries, q), append(c.Args, args)
	if c.Fail != nil {
		return nil, c.Fail
	}
	var matched []string
	for text := range c.ByText {
		if strings.Contains(q, text) {
			matched = append(matched, text)
		}
	}
	switch len(matched) {
	case 0:
		return &RowSet{}, nil
	case 1:
		return &RowSet{Rows: c.ByText[matched[0]]}, nil
	default: // 遍历 map 的先后是随机的：不挑一份，免得时好时坏
		return nil, fmt.Errorf("一条查询对上了 %d 份准备好的行：%q", len(matched), matched)
	}
}

func (c *CannedRows) QueryRow(context.Context, string, ...any) sdk.Row { return nil }

func (c *CannedRows) Ping(context.Context) error { return nil }

func (c *CannedRows) Close() error { return nil }

type RowSet struct {
	Rows [][]any
	At   int
}

func (r *RowSet) Next() bool { r.At++; return r.At <= len(r.Rows) }

func (r *RowSet) Err() error { return nil }

func (r *RowSet) Close() error { return nil }

func (r *RowSet) Scan(dest ...any) error {
	row := r.Rows[r.At-1]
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

var TestHour = time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
