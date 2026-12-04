package query

import (
	"context"
	"strings"
	"testing"
	"time"
)

// 节点详情选 1 小时以上时六张图都有：除 CPU、内存、磁盘、温度外，还有内存压力、主磁盘读写、网络
func TestGetNodeMetricsHistory_AllSeries(t *testing.T) {
	r := &metricsRepository{
		client:   newRecordingCHClient(t, "node-2"),
		nodeRepo: nodeRepoWith(testNode("node-2", "10.0.0.1")),
		ipMapTTL: time.Minute,
	}
	out, err := r.GetNodeMetricsHistory(context.Background(), "node-2", 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"cpu", "memory", "disk", "temp", "memPressure", "diskIO", "network"} {
		if _, ok := out[key]; !ok {
			t.Errorf("缺 %s", key)
		}
	}
}

// 三条新的历史查询：带主机、时间窗与行数上限；网络不算 lo，磁盘读写只看主磁盘那一块
func TestNodeHistoryQueries(t *testing.T) {
	for name, q := range map[string]string{
		"内存压力": memPressureHistoryQuery(900, 604800),
		"磁盘读写": diskIOHistoryQuery(900, 604800),
		"网络":   networkHistoryQuery(900, 604800),
	} {
		for _, must := range []string{"ResourceAttributes['net.host.name'] = ?", "TimeUnix >= now() - INTERVAL 604800 SECOND", "INTERVAL 900 SECOND", "LIMIT "} {
			if !strings.Contains(q, must) {
				t.Errorf("%s 缺少 %q：\n%s", name, must, q)
			}
		}
	}
	if q := networkHistoryQuery(900, 604800); !strings.Contains(q, "!= 'lo'") {
		t.Errorf("网络不算 lo：\n%s", q)
	}
	if q := diskIOHistoryQuery(900, 604800); !strings.Contains(q, "Attributes['device'] = ?") {
		t.Errorf("磁盘读写按主磁盘：\n%s", q)
	}
}
