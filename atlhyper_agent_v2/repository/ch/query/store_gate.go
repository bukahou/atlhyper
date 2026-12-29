// store_gate.go 存监控数据的库从启动起能不能查了。

package query

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/common/logger"
)

// storeTables 各查询用到的几张大表，采集器启动时建
var storeTables = []string{"otel_traces", "otel_logs", "otel_metrics_gauge", "otel_metrics_sum"}

const (
	// tablesGrace 查得了一部分表之后，再等别的表这么久：采集器一张一张建，前后差几秒
	tablesGrace = time.Minute
	// storeAskTimeout 问一次最多等多久
	storeAskTimeout = 10 * time.Second
	// storeRepeatLog 一直没就绪时隔多久再记一次
	storeRepeatLog = 5 * time.Minute
)

// StoreGate 存储从启动起就绪过没有。本程序比存储先起来（存储起不来时 K8s 的状态照样要报），启动后只做一次、
// 隔很久才再做一次的那几样都等它，不然头一次总是查不成。就绪过一次就一直算就绪：之后断了由各查询自己报
type StoreGate struct {
	client sdk.ClickHouseClient
	now    func() time.Time

	mu        sync.Mutex
	ready     bool
	startedAt time.Time // 头一次问的时刻
	partialAt time.Time // 从什么时候起查得了一部分表
	loggedAt  time.Time
}

// NewStoreGate 创建
func NewStoreGate(client sdk.ClickHouseClient) *StoreGate {
	return &StoreGate{client: client, now: time.Now}
}

// Ready 就绪了没有；还没就绪过时现问一次
func (g *StoreGate) Ready(ctx context.Context) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ready {
		return true
	}
	if g.startedAt.IsZero() {
		g.startedAt = g.now()
	}
	missing, reason := g.ask(ctx)
	if ctx.Err() != nil {
		return false
	}
	now := g.now()
	switch {
	case len(missing) == 0:
	case len(missing) == len(storeTables):
		g.partialAt = time.Time{}
		g.logWaiting(now, missing, reason)
		return false
	default:
		if g.partialAt.IsZero() {
			g.partialAt = now
		}
		if now.Sub(g.partialAt) < tablesGrace {
			return false
		}
		logger.Warn("有几张表一直查不了，不再等：用到它们的那几路没有数据", "表", strings.Join(missing, ","), "err", reason)
	}
	g.ready = true
	if waited := now.Sub(g.startedAt); waited > 0 {
		logger.Info("存监控数据的 ClickHouse 就绪了", "等了", waited.Round(time.Second).String())
	}
	return true
}

// ask 哪几张表现在查不了，与头一张查不了的原因
func (g *StoreGate) ask(ctx context.Context) (missing []string, reason error) {
	ctx, cancel := context.WithTimeout(ctx, storeAskTimeout)
	defer cancel()
	for _, table := range storeTables {
		if err := g.readable(ctx, table); err != nil {
			if missing = append(missing, table); reason == nil {
				reason = fmt.Errorf("%s: %w", table, err)
			}
		}
	}
	return missing, reason
}

func (g *StoreGate) readable(ctx context.Context, table string) error {
	// table 来自本文件的清单，非外部输入
	rows, err := g.client.Query(ctx, "SELECT 1 FROM "+table+" LIMIT 1")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
	}
	return rows.Err()
}

func (g *StoreGate) logWaiting(now time.Time, missing []string, reason error) {
	if !g.loggedAt.IsZero() && now.Sub(g.loggedAt) < storeRepeatLog {
		return
	}
	g.loggedAt = now
	logger.Warn("存监控数据的 ClickHouse 还没就绪（连不上，或采集器还没建表）：链路、日志、指标、SLO 先没有，一直在重试；K8s 的状态照常上报",
		"已经等了", now.Sub(g.startedAt).Round(time.Second).String(), "查不了的表", strings.Join(missing, ","), "err", reason)
}

// Wait 等到就绪为止，每隔 every 问一次；ctx 先结束时为 false
func (g *StoreGate) Wait(ctx context.Context, every time.Duration) bool {
	for !g.Ready(ctx) {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(every):
		}
	}
	return true
}
