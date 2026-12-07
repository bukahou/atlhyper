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

// 告警条件「磁盘」回放：与实时读数（fillDisks 的分区）同一批文件系统，每格取最满的那个分区，不只看根分区
func TestDiskFullestHistoryQuery(t *testing.T) {
	q := diskFullestHistoryQuery(900, 604800)
	for _, must := range []string{"ResourceAttributes['net.host.name'] = ?", "TimeUnix >= now() - INTERVAL 604800 SECOND", "INTERVAL 900 SECOND", "LIMIT ",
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
	r := &metricsRepository{client: client, nodeRepo: nodeRepoWith(testNode("node-2", "10.0.0.1")), ipMapTTL: time.Minute}
	pts, err := r.GetNodeDiskFullestHistory(context.Background(), "node-2", 7*24*time.Hour)
	if err != nil || pts == nil {
		t.Fatalf("空结果给空切片：%v %v", pts, err)
	}
	if args := client.recordedArgs(); len(args) != 1 || args[0] != "node-2" {
		t.Errorf("按主机标识查：%v", args)
	}
	if historyIntervalSec(7*24*time.Hour) != 900 || historyIntervalSec(time.Hour) != 60 || historyIntervalSec(12*time.Hour) != 300 {
		t.Error("粒度与节点历史同一个规则")
	}
}
