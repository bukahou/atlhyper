package check

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
)

// 三张表都还留着的最早时间取最晚的那张，保留期跟着那张表走（各表可以留得不一样久）；有一张是空表时两样都不给
func TestFreshness_EarliestWithItsRetention(t *testing.T) {
	db := querytest.SqliteDB(t)
	querytest.MustExec(t, db, `CREATE TABLE parts(name TEXT, at DATETIME, keep INTEGER)`)
	querytest.MustExec(t, db, `INSERT INTO parts VALUES ('otel_metrics_gauge', '2026-01-03 00:00:00', 604800), ('otel_traces', '2026-01-07 12:00:00', 259200), ('otel_logs', '2026-01-02 00:00:00', 0)`)
	client := &querytest.CannedClient{Db: db, Canned: map[string]string{}}
	for _, source := range freshnessSources {
		table := source.table
		client.Canned[freshnessQuery(table)] = `SELECT at FROM parts WHERE name = '` + table + `'`
		client.Canned[earliestQuery(table)] = `SELECT at, keep FROM parts WHERE name = '` + table + `'`
	}
	repo := NewFreshnessQueryRepository(client)
	got, err := repo.GetSignalFreshness(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 1, 7, 12, 0, 0, 0, time.UTC); !got.EarliestAt.Equal(want) || got.EarliestRetentionSeconds == nil || *got.EarliestRetentionSeconds != 259200 {
		t.Errorf("取链路那张表的：%v %v", got.EarliestAt, got.EarliestRetentionSeconds)
	}
	querytest.MustExec(t, db, `UPDATE parts SET at = '1970-01-01 00:00:00' WHERE name = 'otel_logs'`)
	if got, _ := repo.GetSignalFreshness(context.Background()); !got.EarliestAt.IsZero() || got.EarliestRetentionSeconds != nil {
		t.Errorf("有一张是空表：%v %v", got.EarliestAt, got.EarliestRetentionSeconds)
	}
}

// 新到的先在内存里：最近一条取内存里的与盘上的里晚的；盘上还没有时只看内存里的；内存里没有更晚的时给盘上的
func TestFreshness_CountsWhatIsInMemory(t *testing.T) {
	disk, memory := time.Date(2026, 1, 7, 12, 0, 0, 0, time.UTC), time.Date(2026, 1, 7, 12, 0, 50, 0, time.UTC)
	traces := freshnessSources[1]
	const nothing = `SELECT '1970-01-01 00:00:00'`
	at := func(ts time.Time) string { return "SELECT '" + ts.Format(time.DateTime) + "'" }
	for name, c := range map[string]struct {
		stored time.Time
		held   string
		want   time.Time
	}{
		"内存里的晚":    {disk, at(memory), memory},
		"内存里没有更晚的": {disk, nothing, disk},
		"盘上还没有":    {time.Time{}, at(memory), memory},
		"哪里都没有":    {time.Time{}, nothing, time.Time{}},
	} {
		db := querytest.SqliteDB(t)
		querytest.MustExec(t, db, `CREATE TABLE answers(kind TEXT, at DATETIME)`)
		stored := nothing
		if !c.stored.IsZero() {
			stored = at(c.stored)
		}
		querytest.MustExec(t, db, `INSERT INTO answers SELECT 'stored', (`+stored+`)`)
		querytest.MustExec(t, db, `INSERT INTO answers SELECT 'held', (`+c.held+`)`)
		repo := &freshnessRepository{client: &querytest.CannedClient{Db: db, Canned: map[string]string{
			freshnessQuery(traces.table): `SELECT at FROM answers WHERE kind = 'stored'`,
			heldQuery(traces, c.stored):  `SELECT at FROM answers WHERE kind = 'held'`,
		}}}
		got, err := repo.latest(context.Background(), traces)
		if err != nil || !got.Equal(c.want) {
			t.Errorf("%s：%v %v，要 %v", name, got, err, c.want)
		}
	}
	if q := heldQuery(traces, disk); !strings.Contains(q, fmt.Sprintf("Timestamp > fromUnixTimestamp(%d)", disk.Unix()+1)) {
		t.Errorf("要把盘上的都跳过：%s", q)
	}
}

// 新鲜度原本对每张表 SELECT max(时间列) WHERE 时间列 > now()-24h：分区裁剪只到「天」，
// 分区内主键不裁 ⇒ gauge 表每次扫 ≈910 万行 / 70 MiB，每 10s × 每 agent。
// system.parts 的 max_time 是 MergeTree 为每个 part 维护的元数据，读 20 来行就有答案。
func TestFreshnessQuery_ReadsSystemPartsNotTheTable(t *testing.T) {
	q := freshnessQuery("otel_traces")
	for _, must := range []string{"system.parts", "max(max_time)", "active", "'otel_traces'"} {
		if !strings.Contains(q, must) {
			t.Errorf("新鲜度查询缺少 %q:\n%s", must, q)
		}
	}
	if strings.Contains(q, "FROM otel_traces") {
		t.Errorf("新鲜度查询不应再扫业务表:\n%s", q)
	}
}

// system.parts 上空表/无 part 时 max(max_time) 是 1970-01-01 而非 Go 零值；
// Master 只把零值判为 absent，1970 会被当成「48 年前有数据」。
func TestNormalizeFreshnessTime(t *testing.T) {
	epoch := time.Unix(0, 0).UTC()
	real := time.Date(2026, 9, 11, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		in   time.Time
		want time.Time
	}{
		{"零值保持零值", time.Time{}, time.Time{}},
		{"1970 视为无数据", epoch, time.Time{}},
		{"正常时间原样返回", real, real},
	}
	for _, tc := range tests {
		if got := normalizeFreshnessTime(tc.in); !got.Equal(tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
