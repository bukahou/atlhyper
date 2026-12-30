package memorytables

import "fmt"

// statements.go 搭上、拆掉内存表各要执行哪几句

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

// HeldRowsQuery 内存里现在一共多少行（不在盘上的）。
// ⚠️ ClickHouse 报的内存表的 total_rows 把后面那张盘上的也算在内，要减掉
const HeldRowsQuery = "SELECT ifNull(toInt64(sumIf(total_rows, engine = '" + memoryEngine + "')) - toInt64(sumIf(total_rows, engine != '" + memoryEngine + "')), 0)" +
	" FROM system.tables WHERE database = currentDatabase() AND (engine = '" + memoryEngine + "' OR name IN" +
	" (SELECT concat(name, '" + StoreSuffix + "') FROM system.tables WHERE database = currentDatabase() AND engine = '" + memoryEngine + "'))"
