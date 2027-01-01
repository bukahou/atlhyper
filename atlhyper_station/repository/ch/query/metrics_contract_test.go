package query

import (
	"context"
	"strings"
	"testing"
	"time"

	nodequery "AtlHyper/atlhyper_station/repository/ch/query/node"
	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/common/logger/loggertest"
	"AtlHyper/model/metrics"
)

const nodeMetricsMissing = "[契约漂移] Station 查询的 node-exporter 指标未被采集，对应卡片将空白"

// 近期一个节点指标都没有时，看库里从前有没有：从来没有过的是还没装采集节点的部件，不报错；从前有、现在没有的照报
func TestVerifyMetricsCollected_NothingRecent(t *testing.T) {
	recent := "INTERVAL " + metricsCollectedWindow
	for _, tc := range []struct {
		name      string
		rows      map[string][][]any
		wantError bool
		wantSkip  bool
	}{
		{"从来没有过", nil, false, true},
		{"从前有过", map[string][][]any{nodeMetricsEverQuery: {{"node_load1"}}}, true, false},
		{"近期有一部分", map[string][][]any{recent: {{"node_load1"}}}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs, _ := loggertest.CaptureExport(t)
			VerifyMetricsCollected(context.Background(), &querytest.CannedRows{ByText: tc.rows}, false)
			if _, got := logs.Find(nodeMetricsMissing); got != tc.wantError {
				t.Errorf("报错 = %v，要 %v", got, tc.wantError)
			}
			if _, got := logs.Find(nodeMetricsNever); got != tc.wantSkip {
				t.Errorf("说明还没有节点指标 = %v，要 %v", got, tc.wantSkip)
			}
		})
	}
}

// 各台节点上装了 Agent、该到了却一次都没到：按警告记，说清多半是送不到；还没到时候、没装的只留一行说明
func TestVerifyMetricsCollected_AgentsCannotReachUs(t *testing.T) {
	started := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		since time.Time
		after time.Duration
		want  bool
	}{
		{"装了，满 5 分钟", started, 5 * time.Minute, true},
		{"装了，才起来 4 分钟", started, 4 * time.Minute, false},
		{"没有装", time.Time{}, time.Hour, false},
	} {
		_, printed := loggertest.CaptureExport(t)
		VerifyMetricsCollected(context.Background(), &querytest.CannedRows{}, metrics.NodeMetricsDue(tc.since, started.Add(tc.after)))
		if warned := strings.Contains(printed.String(), "level=WARN"); warned != tc.want {
			t.Errorf("%s：警告 = %v：%s", tc.name, warned, printed)
		}
		if tc.want && !strings.Contains(printed.String(), "4318") {
			t.Errorf("要说去看什么：%s", printed)
		}
	}
}

// 近期的查询照常时不多查一次「从前有没有」
func TestVerifyMetricsCollected_AsksEverOnlyWhenEmpty(t *testing.T) {
	loggertest.CaptureExport(t)
	client := &querytest.CannedRows{ByText: map[string][][]any{"INTERVAL " + metricsCollectedWindow: {{"node_load1"}}}}
	VerifyMetricsCollected(context.Background(), client, false)
	for _, q := range client.Queries {
		if strings.Contains(q, nodeMetricsEverQuery) {
			t.Errorf("近期有数据还查了从前：%s", q)
		}
	}
}

// 有没有过节点指标只看集群自己的节点：外面的机器送来的不算
func TestNodeMetricsEverQuery_LeavesMachinesOut(t *testing.T) {
	if !strings.Contains(nodeMetricsEverQuery, nodequery.ClusterNodesOnly) {
		t.Errorf("有没有过节点指标：%s", nodeMetricsEverQuery)
	}
}
