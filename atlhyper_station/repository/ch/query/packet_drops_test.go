package query

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/common/metricnames"
	"AtlHyper/model/metrics"
)

// dropsClient 丢包的四条查询用备好的行；空串 = 查询失败
type dropsClient struct {
	sdk.ClickHouseClient
	db                                *sql.DB
	recent, scraped, windows, buckets string
	asked                             []string
}

const noRows = "SELECT 1 WHERE 1 = 0"

func (c *dropsClient) Query(ctx context.Context, q string, _ ...any) (sdk.Rows, error) {
	name, rows := "recent", c.recent
	switch usual := strings.Contains(q, "< now()"); {
	case usual && strings.Contains(q, metricnames.MetricPacketDrops):
		name, rows = "buckets", c.buckets
	case usual:
		name, rows = "windows", c.windows
	case !strings.Contains(q, metricnames.MetricPacketDrops):
		name, rows = "scraped", c.scraped
	}
	c.asked = append(c.asked, name)
	if rows == "" {
		return nil, sql.ErrConnDone
	}
	return c.db.QueryContext(ctx, rows)
}

func union(rows ...string) string { return strings.Join(rows, " UNION ALL ") }

// dropSeries 一条序列最近这一段：涨了几个、第一次采样的值与它在几秒前
func dropSeries(node, reason, protocol string, delta, first float64, firstAgo int) string {
	now := time.Now().Unix()
	return fmt.Sprintf("SELECT '%s', '%s', '%s', %f, %f, %d, %d", node, reason, protocol, delta, first, now-int64(firstAgo), now-20)
}

// scrapedNode 一台最近这一段第一次、最后一次抓到是几秒前；0 = 一次都没抓到
func scrapedNode(node string, firstAgo, lastAgo int) string {
	at := func(ago int) int64 {
		if ago == 0 {
			return 0
		}
		return time.Now().Unix() - int64(ago)
	}
	return fmt.Sprintf("SELECT '%s', %d, %d", node, at(firstAgo), at(lastAgo))
}

// usualBuckets 平时有丢包的那些段：n 段、每段 count 个
func usualBuckets(node, reason string, n int, count float64) string {
	rows := make([]string, n)
	for i := range rows {
		rows[i] = fmt.Sprintf("SELECT '%s', '%s', %d, %f", node, reason, i, count)
	}
	return union(rows...)
}

func TestPacketDrops_ByNodeAndReason(t *testing.T) {
	client := &dropsClient{db: querytest.SqliteDB(t),
		recent: union(
			dropSeries("node-2", "POLICY_DENIED", "TCP", 57, 0, 600),
			dropSeries("node-2", "UNSUPPORTED_L3_PROTOCOL", "ICMPv6", 12, 90000, 600),
			dropSeries("node-2", "UNSUPPORTED_L2_PROTOCOL", "Unknown", 30, 500, 600),
			dropSeries("node-1", "MISSED_TAIL_CALL", "UDP", 3, 7, 600),
			dropSeries("node-3", "DROP_EP_NOT_READY", "TCP", 6, 9, 600),
			dropSeries("node-3", "SERVICE_BACKEND_NOT_FOUND", "TCP", 2, 9, 600),
			dropSeries("node-1", "UNKNOWN_L3_TARGET_ADDRESS", "TCP", 0, 41, 600)),
		scraped: union(scrapedNode("node-1", 600, 20), scrapedNode("node-2", 600, 20), scrapedNode("node-3", 600, 20), scrapedNode("node-4", 0, 0), scrapedNode("node-5", 640, 590)),
		windows: union("SELECT 'node-1', 1000", "SELECT 'node-2', 100"),
		// 100 段里 10 段各 40 个：95 分位是 40；1000 段里 10 段：平时是 0
		buckets: union(usualBuckets("node-2", "UNSUPPORTED_L3_PROTOCOL", 10, 25), usualBuckets("node-2", "UNSUPPORTED_L2_PROTOCOL", 10, 15), usualBuckets("node-1", "MISSED_TAIL_CALL", 10, 9)),
	}
	got, err := NewPacketDropRepository(client).RecentPacketDrops(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got.WindowSeconds != 600 || time.Since(got.CheckedAt) > time.Minute {
		t.Errorf("%+v", got)
	}
	want := []metrics.NodeDrops{
		{Node: "node-1", Known: true, UsualWindows: 1000, Reasons: []metrics.DropReason{{Reason: "MISSED_TAIL_CALL", Raw: []string{"MISSED_TAIL_CALL"}, Protocols: []string{"UDP"}, Count: 3}}},
		{Node: "node-2", Known: true, UsualWindows: 100, Reasons: []metrics.DropReason{
			{Reason: metrics.DropPolicyDenied, Raw: []string{"POLICY_DENIED"}, Protocols: []string{"TCP"}, Count: 57},
			{Reason: metrics.DropUnsupported, Raw: []string{"UNSUPPORTED_L2_PROTOCOL", "UNSUPPORTED_L3_PROTOCOL"}, Protocols: []string{"Unknown", "ICMPv6"}, Count: 42, Usual: 40}}},
		{Node: "node-3", Known: true, Reasons: []metrics.DropReason{
			{Reason: metrics.DropNotReady, Raw: []string{"DROP_EP_NOT_READY"}, Protocols: []string{"TCP"}, Count: 6},
			{Reason: metrics.DropNoBackend, Raw: []string{"SERVICE_BACKEND_NOT_FOUND"}, Protocols: []string{"TCP"}, Count: 2}}},
		{Node: "node-4", Reasons: []metrics.DropReason{}},
		{Node: "node-5", Reasons: []metrics.DropReason{}},
	}
	if !reflect.DeepEqual(got.Nodes, want) {
		t.Errorf("得到 %+v\n应为 %+v", got.Nodes, want)
	}
}

// 这种原因以前没丢过，计数器是刚冒出来的：第一次采样的值就是新丢的。刚开始采集时不是，那是开机以来的累计
func TestPacketDrops_NewlySeenReason(t *testing.T) {
	client := &dropsClient{db: querytest.SqliteDB(t), windows: noRows, buckets: noRows,
		recent:  union(dropSeries("node-1", "POLICY_DENIED", "TCP", 5, 40, 120), dropSeries("node-2", "POLICY_DENIED", "TCP", 5, 90000, 120), dropSeries("node-3", "POLICY_DENIED", "TCP", 5, 90000, 120)),
		scraped: union(scrapedNode("node-1", 600, 20), scrapedNode("node-2", 120, 20))}
	got, err := NewPacketDropRepository(client).RecentPacketDrops(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []int64{45, 5, 5} {
		if n := got.Nodes[i]; !n.Known || len(n.Reasons) != 1 || n.Reasons[0].Count != want {
			t.Errorf("%+v，应为 %d 个", n, want)
		}
	}
}

// 没有采集（网络插件不是 Cilium、或采集器没抓）：不是错，给空的，也不去查平时
func TestPacketDrops_NotCollected(t *testing.T) {
	client := &dropsClient{db: querytest.SqliteDB(t), recent: noRows, scraped: noRows}
	repo := NewPacketDropRepository(client)
	for range 3 {
		got, err := repo.RecentPacketDrops(t.Context())
		if err != nil || got == nil || got.Nodes == nil || len(got.Nodes) != 0 {
			t.Fatalf("%+v %v", got, err)
		}
	}
	if got := strings.Join(client.asked, ","); got != "recent,scraped" {
		t.Errorf("问了 %s", got)
	}
}

// 一分钟查一次最近的、一小时查一次平时的；查平时失败不算整体失败，留着上一次的
func TestPacketDrops_QueryCost(t *testing.T) {
	client := &dropsClient{db: querytest.SqliteDB(t), recent: dropSeries("node-1", "POLICY_DENIED", "TCP", 5, 1, 600), scraped: scrapedNode("node-1", 600, 20),
		windows: "SELECT 'node-1', 100", buckets: usualBuckets("node-1", "POLICY_DENIED", 50, 8)}
	repo := newPacketDropRepository(client)
	later := func(d time.Duration) { repo.latestAt, repo.usualDue = repo.latestAt.Add(-d), repo.usualDue.Add(-d) }
	ask := func(want string) *metrics.PacketDrops {
		t.Helper()
		client.asked = nil
		got, err := repo.RecentPacketDrops(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if asked := strings.Join(client.asked, ","); asked != want {
			t.Errorf("问了「%s」，应为「%s」", asked, want)
		}
		return got
	}
	ask("recent,scraped,windows,buckets")
	later(30 * time.Second)
	ask("")
	later(time.Minute)
	ask("recent,scraped")
	later(time.Hour)
	client.windows = ""
	if got := ask("recent,scraped,windows"); got.Nodes[0].UsualWindows != 100 || got.Nodes[0].Reasons[0].Usual != 8 {
		t.Errorf("平时的查不到时留着上一次的：%+v", got.Nodes)
	}
	later(2 * time.Minute)
	ask("recent,scraped") // 刚失败过，不每分钟重试
	later(10 * time.Minute)
	client.windows = "SELECT 'node-1', 200"
	if got := ask("recent,scraped,windows,buckets"); got.Nodes[0].UsualWindows != 200 {
		t.Errorf("过十分钟再试：%+v", got.Nodes)
	}
	later(2 * time.Minute)
	client.recent = ""
	if _, err := repo.RecentPacketDrops(t.Context()); err == nil {
		t.Error("最近的查不到要报错，由快照沿用上一份")
	}
}

func TestPacketDropQueries(t *testing.T) {
	for name, c := range map[string]struct {
		q    string
		must []string
	}{
		"最近的":   {recentDropsQuery(), []string{"FROM otel_metrics_sum", "MetricName = 'hubble_drop_total'", "INTERVAL 660 SECOND", "GROUP BY node, reason, protocol, cityHash64(", "LIMIT "}},
		"抓没抓到":  {scrapedNodesQuery(), []string{"FROM otel_metrics_gauge", "ServiceName = 'hubble-drop'", "MetricName = 'up'", "INTERVAL 660 SECOND", "GROUP BY node"}},
		"平时的":   {usualDropsQuery(), []string{"FROM otel_metrics_sum", "MetricName = 'hubble_drop_total'", "INTERVAL 604800 SECOND", "TimeUnix < now() - INTERVAL 3600 SECOND", "GROUP BY node, reason, bucket, cityHash64(", "LIMIT "}},
		"平时有几段": {usualWindowsQuery(), []string{"FROM otel_metrics_gauge", "ServiceName = 'hubble-drop'", "MetricName = 'up'", "Value = 1", "INTERVAL 604800 SECOND", "TimeUnix < now() - INTERVAL 3600 SECOND"}},
	} {
		for _, must := range c.must {
			if !strings.Contains(c.q, must) {
				t.Errorf("%s缺 %q：\n%s", name, must, c.q)
			}
		}
	}
}

func TestUsualDrops(t *testing.T) {
	for _, c := range []struct {
		totals  []float64
		windows int
		want    int64
	}{
		{nil, 100, 0}, {[]float64{500}, 100, 0}, {[]float64{9, 9, 9, 9, 9, 500}, 100, 9}, {[]float64{3, 1, 2}, 3, 3}, {[]float64{4, 4}, 1, 4}, {[]float64{7}, 0, 7},
	} {
		if got := usualDrops(c.totals, c.windows); got != c.want {
			t.Errorf("%v / %d 段：%d，应为 %d", c.totals, c.windows, got, c.want)
		}
	}
}
