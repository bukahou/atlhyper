package middleware

import (
	"fmt"
	"strings"
	"testing"

	"AtlHyper/model/middleware"
)

func TestMiddlewareCurves(t *testing.T) {
	got := middlewareCurves([]middlewareBucket{
		{"cache-0", middleware.MetricRedisMemory, "", 60, 1000, -1},
		{"cache-0", middleware.MetricRedisCommands, "", 60, 5, -1}, // 只有一个点，算不出每秒多少
		{"cache-0", middleware.MetricRedisCommands, "", 120, 5, 7},
		{"cache-0", middleware.MetricRedisEvicted, "", 120, 5, 0.5},
		{"cache-0", middleware.MetricRedisHits, "", 120, 5, 3}, {"cache-0", middleware.MetricRedisMisses, "", 120, 5, 1},
		{"cache-0", middleware.MetricRedisHits, "", 180, 5, 0}, {"cache-0", middleware.MetricRedisMisses, "", 180, 5, 0}, // 没有人读过
		{"main-tidb-0", middleware.MetricTiDBQueries, "OK", 60, 1, 9}, {"main-tidb-0", middleware.MetricTiDBQueries, middleware.ResultError, 60, 1, 1},
		{"main-tidb-0", middleware.DurationCount, "", 60, 1, 10}, {"main-tidb-0", middleware.DurationSum, "", 60, 1, 0.05},
		{"main-pd-0", middleware.MetricPDCluster, middleware.PDUsed, 60, 500, -1}, {"main-pd-1", middleware.MetricPDCluster, middleware.PDUsed, 60, 500, -1},
		{"main-pd-0", middleware.MetricPDCluster, middleware.PDCapacity, 60, 9000, -1},
		{"orders-db-0", middleware.MetricPostgresBackends, "orders", 60, 5, -1}, {"orders-db-0", middleware.MetricPostgresBackends, "postgres", 60, 2, -1}, // 几个库合起来
		{"orders-db-0", middleware.MetricPostgresSize, "orders", 60, 900, -1}, {"orders-db-0", middleware.MetricPostgresSize, "postgres", 60, 100, -1},
		{"orders-db-0", middleware.MetricPostgresCommits, "orders", 60, 5, 3}, {"orders-db-0", middleware.MetricPostgresCommits, "postgres", 60, 5, 1},
		{"orders-db-0", middleware.MetricPostgresBlocksHit, "orders", 60, 5, 99}, {"orders-db-0", middleware.MetricPostgresBlocksRead, "orders", 60, 5, 1},
		{"stock-db-0", middleware.MetricMySQLThreads, "running", 60, 2, -1}, {"stock-db-0", middleware.MetricMySQLThreads, middleware.ThreadsConnected, 60, 8, -1},
		{"stock-db-0", middleware.MetricMySQLQueries, "", 60, 5, 12},
		{"stock-db-0", middleware.MetricMySQLBufferUsed, "clean", 60, 30, -1}, {"stock-db-0", middleware.MetricMySQLBufferUsed, "dirty", 60, 10, -1},
	})
	var lines []string
	for _, c := range got {
		line := c.Pod + " " + c.Key
		for _, p := range c.Points {
			line += fmt.Sprintf(" %d=%v", p.Timestamp.Unix(), p.Value)
		}
		lines = append(lines, line)
	}
	want := ` storage 60=500
cache-0 commands 120=7
cache-0 evicted 120=30
cache-0 hitPct 120=75
cache-0 memory 60=1000
main-tidb-0 avgMs 60=5
main-tidb-0 failedPct 60=10
main-tidb-0 queries 60=10
orders-db-0 commits 60=4
orders-db-0 connections 60=7
orders-db-0 hitPct 60=99
orders-db-0 size 60=1000
stock-db-0 buffer 60=40
stock-db-0 connections 60=8
stock-db-0 queries 60=12`
	if text := strings.Join(lines, "\n"); text != want {
		t.Errorf("得到\n%s\n要\n%s", text, want)
	}
}
