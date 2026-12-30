// Package clickhouse 实现 ClickHouse 客户端
package clickhouse

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_agent_v2/querytrack"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/command"

	ch "github.com/ClickHouse/clickhouse-go/v2"
)

// client ClickHouse 客户端实现
type client struct {
	db    *sql.DB
	slots querySlots
	limit memoryLimit
	admin sync.Mutex // 同一时刻只有一处在独占
}

// NewClient 创建 ClickHouse 客户端
//
// 参数:
//   - endpoint: ClickHouse 地址，如 "clickhouse://localhost:9000"
//   - database: 数据库名
//   - timeout: 连接超时
//   - queryMemory: 一条查询在 ClickHouse 上最多用多少内存（字节），再大也不超过 maxQueryMemory；0 = maxQueryMemory
func NewClient(endpoint, database string, timeout time.Duration, queryMemory int64) (sdk.ClickHouseStore, error) {
	db, err := openDatabase(dsnOf(endpoint, database, timeout))
	if err != nil {
		return nil, fmt.Errorf("open clickhouse: %w", err)
	}

	db.SetMaxOpenConns(maxQueries)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(10 * time.Minute)

	return &client{db: db, limit: memoryLimit{perQuery: queryMemory}}, nil
}

// errAddressUnparsable 地址解析不了。⛔ 不带原因：解析出错的原文里有整串地址，密码也在里面
var errAddressUnparsable = errors.New("ClickHouse 地址（AGENT_CLICKHOUSE_ENDPOINT）解析不了：格式是 clickhouse://用户:密码@主机:端口，密码里字母数字以外的字符要写成百分号转义")

// openDatabase 地址解析不了时照样给出一个连接，每次查询都回 errAddressUnparsable（与连不上一样，页面写查询失败）
func openDatabase(dsn string) (*sql.DB, error) {
	if _, err := ch.ParseDSN(dsn); err != nil {
		return sql.OpenDB(unparsableAddress{}), nil
	}
	return sql.Open("clickhouse", dsn)
}

type unparsableAddress struct{}

func (unparsableAddress) Connect(context.Context) (driver.Conn, error) {
	return nil, errAddressUnparsable
}

func (unparsableAddress) Driver() driver.Driver { return nil }

func dsnOf(endpoint, database string, timeout time.Duration) string {
	return fmt.Sprintf("%s/%s?dial_timeout=%s&read_timeout=%s", endpoint, database, timeout.String(), timeout.String())
}

// Query 见接口：先等名额（见 slots.go），读完或关闭结果时还回去
func (c *client) Query(ctx context.Context, query string, args ...any) (sdk.Rows, error) {
	done, err := c.begin(ctx, query)
	if err != nil {
		return nil, err
	}
	rows, err := c.db.QueryContext(c.limit.apply(ctx), query, args...)
	if c.limit.refused(err) {
		rows, err = c.db.QueryContext(ctx, query, args...)
	}
	if err != nil {
		done(err)
		return nil, err
	}
	return &trackedRows{Rows: rows, done: done}, nil
}

// QueryRow 见接口：名额在 Scan 之后还回去
func (c *client) QueryRow(ctx context.Context, query string, args ...any) sdk.Row {
	done, err := c.begin(ctx, query)
	if err != nil {
		return failedRow{err}
	}
	row := c.db.QueryRowContext(c.limit.apply(ctx), query, args...)
	if c.limit.refused(row.Err()) {
		row = c.db.QueryRowContext(ctx, query, args...)
	}
	return &trackedRow{row: row, done: done}
}

// begin 等到名额才返回；done 在这条查询结束时调一次（多调无妨），还名额并记下用时
func (c *client) begin(ctx context.Context, query string) (done func(error), err error) {
	tracker, who := querytrack.From(ctx), background
	if querytrack.Awaited(ctx) {
		who = awaited
	}
	timing := command.QueryTiming{}
	timing.Operation, timing.Table = describeQuery(query)
	asked := time.Now()
	if err := c.slots.acquire(ctx, who); err != nil {
		timing.Wait, timing.Failed = time.Since(asked), true
		tracker.Add(asked, timing)
		return nil, fmt.Errorf("等 ClickHouse 的空位: %w", err)
	}
	started := time.Now()
	timing.Wait = started.Sub(asked)
	var once sync.Once
	return func(err error) {
		once.Do(func() {
			c.slots.release(who)
			timing.Run, timing.Failed = time.Since(started), err != nil
			tracker.Add(asked, timing)
		})
	}, nil
}

// trackedRows 读完（Next 返回 false 时连接已还给连接池）或关闭时算这条查询结束
type trackedRows struct {
	*sql.Rows
	done func(error)
}

func (r *trackedRows) Next() bool {
	if r.Rows.Next() {
		return true
	}
	r.done(r.Rows.Err())
	return false
}

func (r *trackedRows) Close() error {
	err := r.Rows.Close()
	r.done(r.Rows.Err())
	return err
}

type trackedRow struct {
	row  *sql.Row
	done func(error)
}

func (r *trackedRow) Scan(dest ...any) error {
	err := r.row.Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		r.done(nil) // 没有数据不算查询失败
	} else {
		r.done(err)
	}
	return err
}

// failedRow 没等到名额的单行查询：Scan 时报出来
type failedRow struct{ err error }

func (r failedRow) Scan(...any) error { return r.err }

// describeQuery 这条语句是哪一种、查的哪张表（第一个 FROM 后面的表名；子查询跳过）。语句都是代码里写的，
// 表名是固定的几个；⛔ 不取语句里的别的内容
func describeQuery(query string) (operation, table string) {
	words := strings.Fields(query)
	if len(words) == 0 {
		return "", ""
	}
	operation = strings.ToUpper(words[0])
	if operation == "WITH" {
		operation = "SELECT"
	}
	for i, w := range words[:len(words)-1] {
		if next := words[i+1]; strings.EqualFold(w, "FROM") && !strings.HasPrefix(next, "(") {
			return operation, strings.Trim(next, "),;")
		}
	}
	return operation, ""
}

// Exec 见接口
func (c *client) Exec(ctx context.Context, statement string) error {
	_, err := c.db.ExecContext(ctx, statement)
	return err
}

// Alone 见接口
func (c *client) Alone(ctx context.Context, wait time.Duration, do func() error) error {
	c.admin.Lock()
	defer c.admin.Unlock()
	if err := c.slots.takeAlone(ctx, wait); err != nil {
		return err
	}
	defer c.slots.endAlone()
	return do()
}

func (c *client) Close() error {
	return c.db.Close()
}
