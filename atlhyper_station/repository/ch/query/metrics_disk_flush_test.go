package query

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/metrics"
)

// flushClient 磁盘的三条查询：分区一块、整盘读写一组、刷写用备好的行；flush 为空 = 查询失败
type flushClient struct {
	sdk.ClickHouseClient
	db    *sql.DB
	flush string
	asked int // 刷写那条问了几次
}

func (c *flushClient) Query(ctx context.Context, q string, _ ...any) (sdk.Rows, error) {
	switch {
	case strings.Contains(q, metricDiskFlushes):
		c.asked++
		if c.flush == "" {
			return nil, sql.ErrConnDone
		}
		return c.db.QueryContext(ctx, c.flush)
	case strings.Contains(q, "node_filesystem_size_bytes"):
		return c.db.QueryContext(ctx, "SELECT '/dev/sda2', '/', 'ext4', 1000.0, 400.0, 0.0, 0.0, 0.0")
	}
	return c.db.QueryContext(ctx, "SELECT 'sda', 'node_disk_writes_completed_total', 20.0 UNION ALL SELECT 'sda', 'node_disk_write_time_seconds_total', 0.012")
}

// flushRow 一块盘这一分钟：刷了几次、一共花了几秒
func flushRow(host, device string, flushes, spent float64, seconds int) string {
	return fmt.Sprintf("SELECT '%[1]s', '%[2]s', '%[3]s', %[5]f, %[7]d UNION ALL SELECT '%[1]s', '%[2]s', '%[4]s', %[6]f, %[7]d",
		host, device, metricDiskFlushes, metricDiskFlushSeconds, flushes, spent, seconds)
}

func diskOf(t *testing.T, r *metricsRepository, host string) metrics.NodeDisk {
	t.Helper()
	var nm metrics.NodeMetrics
	if _, err := r.fillDisks(context.Background(), host, &nm); err != nil {
		t.Fatalf("刷写查不到不该让整台的磁盘失败：%v", err)
	}
	if len(nm.Disks) != 1 || nm.Disks[0].AwaitWriteMs != 0.6 {
		t.Fatalf("写入那一组照旧：%+v", nm.Disks)
	}
	return nm.Disks[0]
}

// 刷写平均 = 刷写耗时 ÷ 刷写次数，挂到那块盘的分区上；不满一分钟的按每分钟几次折算；所有节点共用一次查询
func TestDiskFlush_AveragePerDisk(t *testing.T) {
	client := &flushClient{db: querytest.SqliteDB(t), flush: strings.Join([]string{
		flushRow("node-1", "sda", 7, 54.586, 60), flushRow("node-2", "sda", 100, 0.043, 30), flushRow("node-3", "sda", 0, 0, 60),
		"SELECT 'node-4', 'sda', '" + metricDiskFlushes + "', 5.0, 60",
	}, " UNION ALL ")}
	r := &metricsRepository{client: client}
	for host, want := range map[string]metrics.DiskFlush{
		"node-1": {AwaitMs: 7798, PerMinute: 7}, "node-2": {AwaitMs: 0.43, PerMinute: 200}, "node-3": {},
	} {
		if got := diskOf(t, r, host).Flush; got == nil || *got != want {
			t.Errorf("%s：%+v，应为 %+v", host, got, want)
		}
	}
	if got := diskOf(t, r, "node-4").Flush; got != nil {
		t.Errorf("只来了一项，算不出平均：%+v", got)
	}
	if client.asked != 1 {
		t.Errorf("一轮里所有节点共用一次查询，问了 %d 次", client.asked)
	}
}

// 采集器没采、或这一次没查到：没有刷写这个数，磁盘别的照旧
func TestDiskFlush_Absent(t *testing.T) {
	for name, flush := range map[string]string{"没采": flushRow("node-9", "sda", 1, 1, 60), "查询失败": ""} {
		client := &flushClient{db: querytest.SqliteDB(t), flush: flush}
		r := &metricsRepository{client: client}
		for range 3 {
			if got := diskOf(t, r, "node-1").Flush; got != nil {
				t.Errorf("%s：%+v", name, got)
			}
		}
		if client.asked != 1 {
			t.Errorf("%s：同一轮里不反复问，问了 %d 次", name, client.asked)
		}
	}
}

func TestDiskFlushQuery(t *testing.T) {
	q := diskFlushQuery()
	for _, must := range []string{"FROM otel_metrics_sum", "'node_disk_flush_requests_total'", "'node_disk_flush_requests_time_seconds_total'",
		"TimeUnix >= now() - INTERVAL 180 SECOND", "PARTITION BY host, device, MetricName", "last_at - INTERVAL 61 SECOND", "max(TimeUnix) > min(TimeUnix)", "LIMIT "} {
		if !strings.Contains(q, must) {
			t.Errorf("缺 %q：\n%s", must, q)
		}
	}
}
