package query

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
)

var weekStart = time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)

// 节点详情选 1 小时以上时六张图都有：除 CPU、内存、磁盘、温度外，还有内存压力、主磁盘读写、网络
func TestGetNodeMetricsHistory_AllSeries(t *testing.T) {
	r := &metricsRepository{
		client:   newRecordingCHClient(t, "node-2"),
		nodeRepo: nodeRepoWith(querytest.ClusterNode("node-2", "10.0.0.1")),
		ipMapTTL: time.Minute,
	}
	out, err := r.GetNodeMetricsHistory(context.Background(), "node-2", weekStart, weekStart.Add(7*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"cpu", "cpuUser", "cpuSystem", "cpuIOWait", "cpuOther", "memory", "disk", "temp", "tempMax", "memPressure", "diskIO", "diskRead", "diskWrite", "network", "netRx", "netTx"} {
		if _, ok := out[key]; !ok {
			t.Errorf("缺 %s", key)
		}
	}
}

// CPU 用在哪、读与写、收与发：合起来正好是那条总的；查询里各取各的，一条语句带出来
func TestNodeHistory_SplitAddsUp(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	for _, c := range []struct {
		name  string
		row   []any
		run   func(r *metricsRepository) (nodeSeries, error)
		total string
		want  map[string]float64
	}{
		{"CPU", []any{at, 0.6, 0.4, 0.1, 0.05}, func(r *metricsRepository) (nodeSeries, error) {
			return r.queryCPUHistory(t.Context(), nodeSpan{host: "node-1", from: weekStart, to: weekStart.Add(time.Hour)})
		},
			"cpu", map[string]float64{"cpu": 60, "cpuUser": 40, "cpuSystem": 10, "cpuIOWait": 5, "cpuOther": 5}},
		{"网络", []any{at, 1000.0, 200.0}, func(r *metricsRepository) (nodeSeries, error) {
			return r.queryNetworkHistory(t.Context(), nodeSpan{host: "node-1", from: weekStart, to: weekStart.Add(time.Hour)})
		},
			"network", map[string]float64{"network": 1200, "netRx": 1000, "netTx": 200}},
	} {
		series, err := c.run(&metricsRepository{client: &querytest.CannedRows{ByText: map[string][][]any{"net.host.name": {c.row}}}})
		if err != nil {
			t.Fatalf("%s：%v", c.name, err)
		}
		if len(series) != len(c.want) {
			t.Errorf("%s：%v", c.name, series)
		}
		for key, want := range c.want {
			if got := series[key]; len(got) != 1 || got[0].Value != want || !got[0].Timestamp.Equal(at) {
				t.Errorf("%s 的 %s：%v，要 %v", c.name, key, got, want)
			}
		}
	}
	for _, q := range []struct{ query, a, b string }{
		{diskIOHistoryQuery(60), "sumIf(rate, MetricName = 'node_disk_read_bytes_total') AS read_bps", "sumIf(rate, MetricName = 'node_disk_written_bytes_total') AS write_bps"},
		{networkHistoryQuery(60), "sumIf(rate, MetricName = 'node_network_receive_bytes_total') AS rx_bps", "sumIf(rate, MetricName = 'node_network_transmit_bytes_total') AS tx_bps"},
	} {
		if !strings.Contains(q.query, q.a+", "+q.b) {
			t.Errorf("先 %q 后 %q：\n%s", q.a, q.b, q.query)
		}
	}
}

// 三条新的历史查询：带主机、时间窗与行数上限；网络不算 lo，磁盘读写只看主磁盘那一块
func TestNodeHistoryQueries(t *testing.T) {
	for name, q := range map[string]string{
		"内存压力": memPressureHistoryQuery(900),
		"磁盘读写": diskIOHistoryQuery(900),
		"网络":   networkHistoryQuery(900),
	} {
		for _, must := range []string{"ResourceAttributes['net.host.name'] = ?", "TimeUnix >= ? AND TimeUnix < ?", "INTERVAL 900 SECOND", "LIMIT "} {
			if !strings.Contains(q, must) {
				t.Errorf("%s 缺少 %q：\n%s", name, must, q)
			}
		}
	}
	if q := networkHistoryQuery(900); !strings.Contains(q, "!= 'lo'") {
		t.Errorf("网络不算 lo：\n%s", q)
	}
	if q := diskIOHistoryQuery(900); !strings.Contains(q, "Attributes['device'] = ?") {
		t.Errorf("磁盘读写按主磁盘：\n%s", q)
	}
}

// 告警条件「磁盘」回放：与实时读数（fillDisks 的分区）同一批文件系统，每格取最满的那个分区，不只看根分区
func TestDiskFullestHistoryQuery(t *testing.T) {
	q := diskFullestHistoryQuery(900)
	for _, must := range []string{"ResourceAttributes['net.host.name'] = ?", "TimeUnix >= ? AND TimeUnix < ?", "INTERVAL 900 SECOND", "LIMIT ",
		mountedFilesystemCondition, "Attributes['mountpoint']", "max(pct)"} {
		if !strings.Contains(q, must) {
			t.Errorf("缺少 %q：\n%s", must, q)
		}
	}
	if strings.Contains(q, "Attributes['mountpoint'] = '/'") {
		t.Errorf("不只看根分区：\n%s", q)
	}
	if !strings.Contains(nodeDisksNowQuery, mountedFilesystemCondition) {
		t.Errorf("实时的分区与回放同一个过滤：\n%s", nodeDisksNowQuery)
	}
}

// 回放按节点在 ClickHouse 里的主机标识查，粒度与节点历史同一个规则（7 天按 15 分钟）
func TestGetNodeDiskFullestHistory(t *testing.T) {
	client := newRecordingCHClient(t, "node-2")
	r := &metricsRepository{client: client, nodeRepo: nodeRepoWith(querytest.ClusterNode("node-2", "10.0.0.1")), ipMapTTL: time.Minute}
	pts, err := r.GetNodeDiskFullestHistory(context.Background(), "node-2", 7*24*time.Hour)
	if err != nil || pts == nil {
		t.Fatalf("空结果给空切片：%v %v", pts, err)
	}
	if args := client.recordedArgs(); len(args) != 1 || args[0] != "node-2" {
		t.Errorf("按主机标识查：%v", args)
	}
	if sqlpart.HistoryIntervalSec(7*24*time.Hour) != 900 || sqlpart.HistoryIntervalSec(time.Hour) != 60 || sqlpart.HistoryIntervalSec(12*time.Hour) != 300 {
		t.Error("粒度与节点历史同一个规则")
	}
}
