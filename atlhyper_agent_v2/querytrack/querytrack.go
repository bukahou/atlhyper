// Package querytrack 执行一条指令期间发的 ClickHouse 查询：标出「有人在等结果」（比定时刷新概览先拿到空位），
// 并记下每条等了多久、跑了多久。随 ctx 从执行指令的服务层传到 ClickHouse 客户端，中间的仓库不用管它。
package querytrack

import (
	"context"
	"sync"
	"time"

	"AtlHyper/model_v3/command"
)

type ctxKey struct{}

type nobodyWaitingKey struct{}

// Tracker 一条指令的查询记录
type Tracker struct {
	start time.Time

	mu      sync.Mutex
	queries []command.QueryTiming
	omitted int
}

// Start 从这里起，用返回的 ctx 发的查询都算这条指令的
func Start(ctx context.Context) (context.Context, *Tracker) {
	t := &Tracker{start: time.Now()}
	return context.WithValue(ctx, ctxKey{}, t), t
}

// From ctx 里的记录；nil = 不是指令发的查询（定时刷新、自查等）
func From(ctx context.Context) *Tracker {
	t, _ := ctx.Value(ctxKey{}).(*Tracker)
	return t
}

// NobodyWaiting 这条指令的查询没有人在等（主控在后台提前备数据）：用时照记，空位先给有人在等的
func NobodyWaiting(ctx context.Context) context.Context {
	return context.WithValue(ctx, nobodyWaitingKey{}, true)
}

// Awaited 有没有人在等这次查询的结果
func Awaited(ctx context.Context) bool {
	return From(ctx) != nil && ctx.Value(nobodyWaitingKey{}) == nil
}

// Add 记一条查询：asked 是要发的时刻。最多列 command.MaxQueryTimings 条，多的只计数。t 为 nil 时什么都不做
func (t *Tracker) Add(asked time.Time, q command.QueryTiming) {
	if t == nil {
		return
	}
	q.Offset = asked.Sub(t.start)
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.queries) >= command.MaxQueryTimings {
		t.omitted++
		return
	}
	t.queries = append(t.queries, q)
}

// Timing 到现在为止的记录；一条查询都没发过时为 nil
func (t *Tracker) Timing() *command.Timing {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.queries) == 0 {
		return nil
	}
	return &command.Timing{Queries: append([]command.QueryTiming(nil), t.queries...), Omitted: t.omitted}
}
