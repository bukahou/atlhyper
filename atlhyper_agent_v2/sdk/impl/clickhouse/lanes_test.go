package clickhouse

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	chdriver "github.com/ClickHouse/clickhouse-go/v2"

	"AtlHyper/atlhyper_agent_v2/querytrack"
)

// slowCH 假的 ClickHouse：每条查询占住连接 cost 这么久，返回零行；记下同时在跑几条
type slowCH struct {
	cost         time.Duration
	running, max atomic.Int32
	total        atomic.Int32
}

func (s *slowCH) Connect(context.Context) (driver.Conn, error) { return &slowConn{s}, nil }
func (s *slowCH) Driver() driver.Driver                        { return nil }

type slowConn struct{ srv *slowCH }

func (c *slowConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (c *slowConn) Close() error                        { return nil }
func (c *slowConn) Begin() (driver.Tx, error)           { return nil, driver.ErrSkip }

func (c *slowConn) QueryContext(ctx context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
	n := c.srv.running.Add(1)
	defer c.srv.running.Add(-1)
	c.srv.total.Add(1)
	for {
		m := c.srv.max.Load()
		if n <= m || c.srv.max.CompareAndSwap(m, n) {
			break
		}
	}
	select {
	case <-time.After(c.srv.cost):
		return noRows{}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type noRows struct{}

func (noRows) Columns() []string         { return []string{"x"} }
func (noRows) Close() error              { return nil }
func (noRows) Next([]driver.Value) error { return io.EOF }

func newTestClient(srv *slowCH) *client {
	db := sql.OpenDB(srv)
	db.SetMaxOpenConns(maxQueries)
	db.SetMaxIdleConns(2)
	return &client{db: db}
}

// runOne 发一条并读完
func runOne(ctx context.Context, c *client) error {
	rows, err := c.Query(ctx, "SELECT x FROM otel_traces")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
	}
	return rows.Err()
}

// refreshStorm 定时刷新概览的样子：4 台机器各 9 路，加上 12 路概览与列表，每路连着查两条
func refreshStorm(ctx context.Context, c *client) *sync.WaitGroup {
	var wg sync.WaitGroup
	for range 4*9 + 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 2 {
				_ = runOne(ctx, c)
			}
		}()
	}
	return &wg
}

// 定时刷新正摊开着几十条的时候，页面的查询（依赖图：连着 4 条）要多久
func TestPageQueriesDuringRefresh(t *testing.T) {
	srv := &slowCH{cost: 20 * time.Millisecond}
	c := newTestClient(srv)
	defer c.Close()
	start := time.Now()
	storm := refreshStorm(context.Background(), c)
	time.Sleep(10 * time.Millisecond)
	pageStart := time.Now()
	ctx, asked := querytrack.Start(context.Background())
	for range 4 {
		if err := runOne(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	page := time.Since(pageStart)
	storm.Wait()
	refresh := time.Since(start)
	t.Logf("单条 %v；页面连着 4 条用了 %v，整轮刷新（96 条）用了 %v，ClickHouse 上最多同时 %d 条", srv.cost, page.Round(time.Millisecond), refresh.Round(time.Millisecond), srv.max.Load())
	if page > 10*srv.cost {
		t.Errorf("页面的 4 条用了 %v（自己只要 %v）：在和定时刷新排队", page, 4*srv.cost)
	}
	if srv.max.Load() > maxQueries {
		t.Errorf("同时 %d 条", srv.max.Load())
	}
	timing := asked.Timing()
	if len(timing.Queries) != 4 {
		t.Fatalf("应记下 4 条：%+v", timing)
	}
	for i, q := range timing.Queries {
		if q.Operation != "SELECT" || q.Table != "otel_traces" || q.Run < srv.cost || q.Failed || i > 0 && q.Offset < timing.Queries[i-1].Offset+srv.cost {
			t.Errorf("第 %d 条的用时：%+v", i+1, q)
		}
	}
}

// 页面一直忙着的时候定时刷新也往前走（两边都在等时页面最多占 awaitedShare 条）
func TestRefreshKeepsGoingWhilePagesAreBusy(t *testing.T) {
	srv := &slowCH{cost: 5 * time.Millisecond}
	c := newTestClient(srv)
	defer c.Close()
	busy, stop := context.WithCancel(context.Background())
	page, _ := querytrack.Start(busy)
	var pages sync.WaitGroup
	for range 12 {
		pages.Add(1)
		go func() {
			defer pages.Done()
			for busy.Err() == nil {
				_ = runOne(page, c)
			}
		}()
	}
	start := time.Now()
	refreshStorm(context.Background(), c).Wait()
	took := time.Since(start)
	stop()
	pages.Wait()
	// 96 条、每条 5 毫秒：至少有 2 条的份时约 240 毫秒，一条都分不到就永远做不完
	if took > time.Second {
		t.Errorf("页面忙着时一轮刷新用了 %v", took)
	}
}

// 名额：空出来的先给有人在等的；只有一类时可以用满；等的过程中放弃了不占名额
func TestQuerySlots(t *testing.T) {
	var s querySlots
	bg := context.Background()
	for range maxQueries {
		if err := s.acquire(bg, background); err != nil {
			t.Fatal(err)
		}
	}
	got := make(chan audience, 2)
	wait := func(who audience) {
		go func() {
			if s.acquire(bg, who) == nil {
				got <- who
			}
		}()
	}
	queued := func(who audience, n int) {
		t.Helper()
		for deadline := time.Now().Add(time.Second); ; time.Sleep(time.Millisecond) {
			s.mu.Lock()
			now := len(s.waiting[who])
			s.mu.Unlock()
			if now == n {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("在等的 %d 条，应为 %d", now, n)
			}
		}
	}
	wait(background)
	queued(background, 1)
	wait(awaited)
	queued(awaited, 1)
	s.release(background)
	if first := <-got; first != awaited {
		t.Errorf("空出来的先给了没人在等的")
	}
	gone, cancel := context.WithCancel(bg)
	left := make(chan error)
	go func() { left <- s.acquire(gone, awaited) }()
	queued(awaited, 1)
	cancel()
	if err := <-left; !errors.Is(err, context.Canceled) {
		t.Errorf("放弃等待：%v", err)
	}
	for range maxQueries - 1 {
		s.release(background)
	}
	<-got
	s.release(background)
	s.release(awaited)
	if s.running != [2]int{} || len(s.waiting[awaited])+len(s.waiting[background]) != 0 {
		t.Errorf("都还了之后：在跑 %v，在等 %v", s.running, s.waiting)
	}
	for range maxQueries {
		if err := s.acquire(bg, awaited); err != nil {
			t.Fatal(err)
		}
	}
	if s.running[awaited] != maxQueries {
		t.Errorf("没有刷新在等时页面可以用满：%d", s.running[awaited])
	}
}

// 名额与轮到同时发生的放弃不会漏名额
func TestQuerySlots_CancelRace(t *testing.T) {
	var s querySlots
	var wg sync.WaitGroup
	for i := range 2000 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(i%7)*10*time.Microsecond)
			defer cancel()
			if s.acquire(ctx, audience(i%2)) == nil {
				s.release(audience(i % 2))
			}
		}()
	}
	wg.Wait()
	if s.running != [2]int{} {
		t.Errorf("漏了名额：%v", s.running)
	}
}

// 没读完就关、关两次、查询出错：名额都只还一次
func TestClient_ReleasesOnce(t *testing.T) {
	srv := &slowCH{}
	c := newTestClient(srv)
	defer c.Close()
	rows, err := c.Query(context.Background(), "SELECT 1")
	if err != nil {
		t.Fatal(err)
	}
	_ = rows.Close()
	_ = rows.Close()
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Query(gone, "SELECT 1"); err == nil {
		t.Error("ctx 已结束应报错")
	}
	var x any
	if err := c.QueryRow(context.Background(), "SELECT 1").Scan(&x); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("单行没有数据：%v", err)
	}
	if err := c.QueryRow(gone, "SELECT 1").Scan(&x); err == nil {
		t.Error("ctx 已结束的单行查询应报错")
	}
	if c.slots.running != [2]int{} {
		t.Errorf("名额没还清：%v", c.slots.running)
	}
}

func TestDescribeQuery(t *testing.T) {
	for query, want := range map[string][2]string{
		"\n SELECT count() FROM otel_traces WHERE ServiceName = 'shop'":  {"SELECT", "otel_traces"},
		"with a as (select 1 from (select x from otel_logs) y) select 1": {"SELECT", "otel_logs"},
		"SELECT 1":           {"SELECT", ""},
		"":                   {"", ""},
		"SELECT 'FROM' FROM": {"SELECT", ""},
	} {
		if op, table := describeQuery(query); op != want[0] || table != want[1] {
			t.Errorf("%q：%s %s，应为 %v", query, op, table, want)
		}
	}
}

// 主控在后台备数据的指令：有指令的记录，但没有人在等，与定时刷新排在一起
func TestNobodyWaitingIsBackground(t *testing.T) {
	c := newTestClient(&slowCH{cost: 20 * time.Millisecond})
	defer c.Close()
	ctx, tracker := querytrack.Start(context.Background())
	done, err := c.begin(querytrack.NobodyWaiting(ctx), "SELECT 1")
	if err != nil {
		t.Fatal(err)
	}
	if c.slots.running != [2]int{awaited: 0, background: 1} {
		t.Errorf("在跑的：%v", c.slots.running)
	}
	done(nil)
	if timing := tracker.Timing(); timing == nil || len(timing.Queries) != 1 {
		t.Errorf("用时照记：%+v", timing)
	}
}

// readonlyCH 用户只读：带设置的查询被拒绝（READONLY），不带的照常
type readonlyCH struct {
	slowCH
	refusals atomic.Int32
}

func (s *readonlyCH) Connect(context.Context) (driver.Conn, error) {
	return &readonlyConn{slowConn{&s.slowCH}, s}, nil
}

type readonlyConn struct {
	slowConn
	srv *readonlyCH
}

func (c *readonlyConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	if c.srv.refusals.CompareAndSwap(0, 1) {
		return nil, &chdriver.Exception{Code: codeReadonly, Message: "Cannot modify 'max_memory_usage' setting in readonly mode"}
	}
	return c.slowConn.QueryContext(ctx, q, args)
}

// 只读用户设不了内存上限：第一条换成不带上限再发一次、照常有结果，之后都不带；别的错误不重发
func TestReadonlyUserStillQueries(t *testing.T) {
	srv := &readonlyCH{}
	c := &client{db: sql.OpenDB(srv)}
	defer c.Close()
	if err := runOne(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	if !c.limit.off.Load() || srv.total.Load() != 1 {
		t.Errorf("之后不带上限 = %v，成功了 %d 条", c.limit.off.Load(), srv.total.Load())
	}
	bg := context.Background()
	if c.limit.apply(bg) != bg {
		t.Error("之后还带着上限")
	}
	var other memoryLimit
	if other.refused(errors.New("i/o timeout")) || other.refused(nil) || other.apply(bg) == bg {
		t.Error("别的错误不该当成只读")
	}
}
