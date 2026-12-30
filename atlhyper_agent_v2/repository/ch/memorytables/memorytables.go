// Package memorytables 新到的监控数据先留在 ClickHouse 的内存里，攒够一段再一次写到盘上。
//
// 采集器每几秒写一次库。每写一次，ClickHouse 都要拿这几行与已有的大块重新合并：盘上写的是数据本身的几十倍，
// 多少只看写了几次。所以在每张表前面放一张内存表（Buffer 引擎）：采集器写进内存，每 hold 落一次盘。
//
//	otel_traces        内存表。采集器写它，各处查它：内存里的与盘上的一起给
//	otel_traces_store  盘上的那张（原来的 otel_traces 改了名），落盘写到这里
//
// 内存表用原来的名字，采集器的配置与各处的查询都不用改。改名只改元数据，不搬数据。
//
// 落盘由本程序掐点，不靠 ClickHouse 自己到时间落（那只留作本程序不在时的后手）：查询先定下读盘上哪些块、再去读内存，
// 中间正好落了盘的话，这一段两边都读不到，会凭空少一分钟的数。经 ClickHouseStore.Alone 与自己的查询错开就不会。
//
// 正常关停时 ClickHouse 自己落盘；被强行结束、断电时，内存里没落的那一段就没有了。
package memorytables

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/machine"
)

const (
	// StoreSuffix 盘上那张表的名字 = 原来的名字加它
	StoreSuffix = "_store"

	tracesTable   = "otel_traces"
	traceIDsTable = "otel_traces_trace_id_ts"    // 一条链路从什么时候到什么时候，按编号打开链路时先查它
	traceIDsView  = "otel_traces_trace_id_ts_mv" // 链路写进来时由它算出上面那张
)

// tables 放内存表的几张，都由采集器建。编号那张要在链路之前：视图写进它
var tables = []string{
	traceIDsTable, tracesTable, "otel_logs", machine.LogsTable,
	"otel_metrics_gauge", "otel_metrics_sum", "otel_metrics_histogram", "otel_metrics_exponential_histogram", "otel_metrics_summary",
}

const (
	// leftAlone 本程序不在时，ClickHouse 自己隔多久落一次（秒）
	leftAlone = 300
	// maxRows / maxBytes 一张表在内存里最多多少，超过的当场落盘：突然来很多日志时不能把 ClickHouse 的内存占满
	maxRows  = 500_000
	maxBytes = 64 << 20

	// lookEvery 隔多久看一次该不该落盘；刚起来的 settling 里同时看表建好没有，之后还缺的（没有人用的那几种）隔 lookLater 再看
	lookEvery = 2 * time.Second
	settling  = 5 * time.Minute
	lookLater = time.Minute
	// quietWait 等查询的空当，一次最多让新来的查询等这么久；等不到就先放它们过去，下一次再等
	quietWait = time.Second
	// overdue 到点之后这么久还等不到空当，就不等了：正在跑的那几条可能少算这一段，好过一直不落
	overdue = 30 * time.Second
	// statementTimeout 一条语句最多等多久。盘卡住时落盘会很久
	statementTimeout = 30 * time.Second
)

// Keeper 搭好内存表，到点落盘
type Keeper struct {
	store sdk.ClickHouseStore
	hold  time.Duration
	now   func() time.Time
	log   *logger.ModuleLogger

	started time.Time
	looked  time.Time            // 上一次看有哪些表
	flushed map[string]time.Time // 搭好了的表，各自上一次落盘
	said    string               // 上一次记下的问题：同一句不重复记
}

// NewKeeper hold 是在内存里留多久；0 = 不留，把以前搭的拆掉
func NewKeeper(store sdk.ClickHouseStore, hold time.Duration) *Keeper {
	return &Keeper{store: store, hold: hold, now: time.Now, log: logger.Module("MemoryTables"), flushed: map[string]time.Time{}}
}

// Run 一直跑到 ctx 结束。表由采集器建，它比本程序晚起来也没关系：出现一张搭一张
func (k *Keeper) Run(ctx context.Context) {
	k.started = k.now()
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for {
		k.round(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (k *Keeper) round(ctx context.Context) {
	now := k.now()
	hurry := k.hold > 0 && now.Sub(k.started) < settling
	if len(k.flushed) < len(tables) && (hurry || now.Sub(k.looked) >= lookLater) {
		k.looked = now
		if err := k.Arrange(ctx); err != nil && ctx.Err() == nil {
			k.complain("内存表还没有搭好，新数据照旧直接写到盘上", err)
		}
	}
	if k.hold <= 0 {
		return
	}
	for _, table := range tables {
		at, ready := k.flushed[table]
		late := k.now().Sub(at) - k.hold
		if !ready || late < 0 {
			continue
		}
		wait := quietWait
		if late > overdue {
			wait = 0
		}
		switch err := k.flush(ctx, table, wait); {
		case err == nil:
			k.flushed[table] = k.now()
		case late > overdue && ctx.Err() == nil:
			k.complain("内存里的数据落不了盘，留在内存里再试", err)
		}
	}
}

func (k *Keeper) complain(what string, err error) {
	if text := what + err.Error(); text != k.said {
		k.said = text
		k.log.Warn(what, "err", err)
	}
}

// layout 现在库里有哪些表，名字 → 引擎
func (k *Keeper) layout(ctx context.Context) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, statementTimeout)
	defer cancel()
	rows, err := k.store.Query(ctx, "SELECT name, engine FROM system.tables WHERE database = currentDatabase()")
	if err != nil {
		return nil, fmt.Errorf("查有哪些表: %w", err)
	}
	defer rows.Close()
	engines := map[string]string{}
	for rows.Next() {
		var name, engine string
		if err := rows.Scan(&name, &engine); err != nil {
			return nil, fmt.Errorf("读有哪些表: %w", err)
		}
		engines[name] = engine
	}
	return engines, rows.Err()
}

const memoryEngine = "Buffer"

// Arrange 按 hold 把已经有的表搭成该有的样子；重复做无妨，做到一半断了接着做
func (k *Keeper) Arrange(ctx context.Context) error {
	engines, err := k.layout(ctx)
	if err != nil {
		return err
	}
	var changed []string
	defer func() {
		if len(changed) > 0 {
			k.log.Info("改了新数据写在哪里", "先在内存里留", k.hold.String(), "表", strings.Join(changed, ","))
		}
	}()
	for _, table := range tables {
		if _, ready := k.flushed[table]; ready {
			continue
		}
		steps, ok := steps(engines, table, k.hold > 0)
		if !ok {
			continue // 采集器还没有建
		}
		if len(steps) > 0 {
			if err := k.alone(ctx, steps); err != nil {
				return fmt.Errorf("%s: %w", table, err)
			}
			changed = append(changed, table)
		}
		k.flushed[table] = k.now()
	}
	return nil
}

func (k *Keeper) alone(ctx context.Context, statements []string) error {
	ctx, cancel := context.WithTimeout(ctx, statementTimeout)
	defer cancel()
	return k.store.Alone(ctx, statementTimeout, func() error {
		for _, s := range statements {
			if err := k.store.Exec(ctx, s); err != nil {
				return fmt.Errorf("%w（%s）", err, firstWords(s))
			}
		}
		return nil
	})
}

func firstWords(statement string) string {
	return strings.Join(strings.Fields(statement)[:4], " ")
}

// Flush 把内存里的都写到盘上，不等到点
func (k *Keeper) Flush(ctx context.Context) error {
	var failed []error
	for _, table := range tables {
		if _, ready := k.flushed[table]; ready {
			failed = append(failed, k.flush(ctx, table, statementTimeout))
		}
	}
	return errors.Join(failed...)
}

// flush 一张表落盘。等一次查询的空当，最多等 wait；0 = 不等
func (k *Keeper) flush(ctx context.Context, table string, wait time.Duration) error {
	write := func() error {
		ctx, cancel := context.WithTimeout(ctx, statementTimeout)
		defer cancel()
		return k.store.Exec(ctx, "OPTIMIZE TABLE "+table) // 对内存表来说就是落盘
	}
	err := error(nil)
	if wait > 0 {
		err = k.store.Alone(ctx, wait, write)
	} else {
		err = write()
	}
	if err != nil {
		return fmt.Errorf("%s: %w", table, err)
	}
	return nil
}

// steps 把 table 搭成（inMemory）或拆掉内存表要做哪几句；ok 为假 = 表还不存在
func steps(engines map[string]string, table string, inMemory bool) (statements []string, ok bool) {
	front, back := engines[table], engines[table+StoreSuffix]
	if front == "" && back != "" { // 上一次做到一半
		statements = append(statements, "RENAME TABLE "+table+StoreSuffix+" TO "+table)
		front, back = back, ""
	}
	switch {
	case front == "":
		return nil, false
	case front != memoryEngine && back == memoryEngine: // 建了内存表、还没有换过来：里面是空的
		statements = append(statements, "DROP TABLE "+table+StoreSuffix+" SYNC")
		if inMemory {
			statements = append(statements, putInFront(table)...)
		}
	case inMemory && front != memoryEngine && back == "":
		statements = append(statements, putInFront(table)...)
	case !inMemory && front == memoryEngine:
		statements = append(statements, takeAway(table)...)
	}
	return statements, true
}

// putInFront 建一张内存表，再与原来的交换名字：交换是一步，中间没有「表不存在」的时候
func putInFront(table string) []string {
	back := table + StoreSuffix
	thresholds := fmt.Sprintf("%d, %d, %d, %d, %d, %d", leftAlone, leftAlone, maxRows, maxRows, maxBytes, maxBytes)
	statements := []string{
		"CREATE TABLE " + back + " AS " + table + " ENGINE = Buffer(currentDatabase(), '" + back + "', 1, " + thresholds + ")",
		"EXCHANGE TABLES " + table + " AND " + back,
	}
	return withView(table, statements)
}

func takeAway(table string) []string {
	return withView(table, []string{
		"OPTIMIZE TABLE " + table,
		"DROP TABLE " + table + " SYNC",
		"RENAME TABLE " + table + StoreSuffix + " TO " + table,
	})
}

// withView 链路那张表换的时候，算编号的视图要重建：它认的是建的那一刻的表。没有它的那一会儿写进来的，事后补上
// （多补的无妨，查的时候取最早与最晚）
func withView(table string, statements []string) []string {
	if table != tracesTable {
		return statements
	}
	const of = " SELECT TraceId, min(Timestamp) AS Start, max(Timestamp) AS End FROM " + tracesTable
	out := append([]string{"DROP VIEW IF EXISTS " + traceIDsView + " SYNC"}, statements...)
	return append(out,
		"CREATE MATERIALIZED VIEW "+traceIDsView+" TO "+traceIDsTable+" AS"+of+" WHERE TraceId != '' GROUP BY TraceId",
		"INSERT INTO "+traceIDsTable+of+" WHERE TraceId != '' AND Timestamp > now() - INTERVAL 10 MINUTE GROUP BY TraceId")
}
