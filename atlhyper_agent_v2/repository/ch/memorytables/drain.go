package memorytables

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_agent_v2/sdk"
)

// drainEvery 隔多久再看一次内存里空了没有
const drainEvery = time.Second

// Drain 在 ClickHouse 停之前用：把内存里的落完。采集器正同时退出，还会把手里攒着的写进来，所以落到连着两次都是空的为止。
// ⛔ 不靠 ClickHouse 关停时自己落：24.8 上那一段会丢。
//
// 由清单里的停前钩子起一个单独的进程来做（atlhyper-station drain-memory），不在跑着的那个里做：它排在 ClickHouse 后面停，
// 轮到它退出时库已经没有了
func Drain(ctx context.Context, store sdk.ClickHouseStore) error {
	k := NewKeeper(store, 0)
	engines, err := k.layout(ctx)
	if err != nil {
		return err
	}
	var held []string
	for _, table := range tables {
		if engines[table] == memoryEngine {
			held = append(held, table)
		}
	}
	for empty := 0; len(held) > 0 && empty < 2; {
		rows, err := rowsHeld(ctx, store)
		if err != nil {
			return err
		}
		if empty++; rows > 0 {
			empty = 0
			for _, table := range held {
				if err := k.flush(ctx, table, 0); err != nil {
					return fmt.Errorf("落盘: %w", err)
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(drainEvery):
		}
	}
	return nil
}

// rowsHeld 内存里现在一共多少行
func rowsHeld(ctx context.Context, store sdk.ClickHouseStore) (rows uint64, err error) {
	err = store.QueryRow(ctx, "SELECT toUInt64(ifNull(sum(total_rows), 0)) FROM system.tables WHERE database = currentDatabase() AND engine = '"+memoryEngine+"'").Scan(&rows)
	if err != nil {
		return 0, fmt.Errorf("看内存里还有多少: %w", err)
	}
	return rows, nil
}
