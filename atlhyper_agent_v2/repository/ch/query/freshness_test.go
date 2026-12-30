package query

import (
	"context"
	"testing"
	"time"
)

// 三张表都还留着的最早时间取最晚的那张，保留期跟着那张表走（各表可以留得不一样久）；有一张是空表时两样都不给
func TestFreshness_EarliestWithItsRetention(t *testing.T) {
	db := sqliteDB(t)
	mustExec(t, db, `CREATE TABLE parts(name TEXT, at DATETIME, keep INTEGER)`)
	mustExec(t, db, `INSERT INTO parts VALUES ('otel_metrics_gauge', '2026-01-03 00:00:00', 604800), ('otel_traces', '2026-01-07 12:00:00', 259200), ('otel_logs', '2026-01-02 00:00:00', 0)`)
	client := &cannedClient{db: db, canned: map[string]string{}}
	for _, source := range freshnessSources {
		table := source.table
		client.canned[freshnessQuery(table)] = `SELECT at FROM parts WHERE name = '` + table + `'`
		client.canned[earliestQuery(table)] = `SELECT at, keep FROM parts WHERE name = '` + table + `'`
	}
	repo := NewFreshnessQueryRepository(client)
	got, err := repo.GetSignalFreshness(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 1, 7, 12, 0, 0, 0, time.UTC); !got.EarliestAt.Equal(want) || got.EarliestRetentionSeconds == nil || *got.EarliestRetentionSeconds != 259200 {
		t.Errorf("取链路那张表的：%v %v", got.EarliestAt, got.EarliestRetentionSeconds)
	}
	mustExec(t, db, `UPDATE parts SET at = '1970-01-01 00:00:00' WHERE name = 'otel_logs'`)
	if got, _ := repo.GetSignalFreshness(context.Background()); !got.EarliestAt.IsZero() || got.EarliestRetentionSeconds != nil {
		t.Errorf("有一张是空表：%v %v", got.EarliestAt, got.EarliestRetentionSeconds)
	}
}
