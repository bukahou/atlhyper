package check

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/common/logger/loggertest"
)

// tablesClient 只有 tables 里的表查得了的 ClickHouse；down 时一张都查不了
type tablesClient struct {
	mu      sync.Mutex
	down    bool
	tables  map[string]bool
	queries int
}

func (c *tablesClient) set(down bool, tables ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.down, c.tables = down, map[string]bool{}
	for _, t := range tables {
		c.tables[t] = true
	}
}

func (c *tablesClient) asked() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.queries
}

func (c *tablesClient) Query(_ context.Context, q string, _ ...any) (sdk.Rows, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.queries++
	if c.down {
		return nil, errors.New("dial tcp 127.0.0.1:9000: connect: connection refused")
	}
	for t := range c.tables {
		if strings.Contains(q, " FROM "+t+" ") {
			return &querytest.RowSet{}, nil
		}
	}
	return nil, errors.New("code: 60, message: Unknown table")
}

func (c *tablesClient) QueryRow(context.Context, string, ...any) sdk.Row { panic("用不到") }
func (c *tablesClient) Close() error                                     { return nil }

// 连不上、表还没建都不算就绪；全都查得了才算，之后不再问
func TestStoreGate_Ready(t *testing.T) {
	loggertest.CaptureExport(t)
	now := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	client := &tablesClient{}
	gate := NewStoreGate(client)
	gate.now = func() time.Time { return now }

	client.set(true)
	if gate.Ready(t.Context()) {
		t.Error("连不上时不算就绪")
	}
	client.set(false)
	if gate.Ready(t.Context()) {
		t.Error("一张表都没有时不算就绪")
	}
	client.set(false, storeTables...)
	if !gate.Ready(t.Context()) {
		t.Error("表都查得了就是就绪")
	}
	asked := client.asked()
	client.set(true)
	if !gate.Ready(t.Context()) || client.asked() != asked {
		t.Error("就绪过一次就不再问：之后断了由各查询自己报")
	}
}

// 采集器一张一张建表：刚建了一部分时等它建完；一直只有一部分的（自己配的采集器少接了一路）不等到底，有的那几路照样能看
func TestStoreGate_SomeTablesOnly(t *testing.T) {
	loggertest.CaptureExport(t)
	now := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	client := &tablesClient{}
	client.set(false, "otel_traces")
	gate := NewStoreGate(client)
	gate.now = func() time.Time { return now }
	if gate.Ready(t.Context()) {
		t.Error("刚有一张表时先等别的")
	}
	now = now.Add(tablesGrace - time.Second)
	if gate.Ready(t.Context()) {
		t.Error("还没等够")
	}
	now = now.Add(time.Second)
	if !gate.Ready(t.Context()) {
		t.Error("等够了还只有一部分：不再等")
	}
}

// Wait 等到就绪为止；停了就不等
func TestStoreGate_Wait(t *testing.T) {
	loggertest.CaptureExport(t)
	client := &tablesClient{}
	client.set(true)
	gate := NewStoreGate(client)
	done := make(chan bool, 1)
	go func() { done <- gate.Wait(t.Context(), time.Millisecond) }()
	select {
	case <-done:
		t.Fatal("还没就绪就不等了")
	case <-time.After(30 * time.Millisecond):
	}
	client.set(false, storeTables...)
	select {
	case ok := <-done:
		if !ok {
			t.Error("就绪了应当是 true")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("就绪之后还在等")
	}

	client.set(true)
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	if NewStoreGate(client).Wait(stopped, time.Millisecond) {
		t.Error("停了应当是 false")
	}
}
