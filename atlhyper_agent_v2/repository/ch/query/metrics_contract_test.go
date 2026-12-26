package query

import (
	"context"
	"strings"
	"testing"

	"AtlHyper/common/logger/loggertest"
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
			VerifyMetricsCollected(context.Background(), &cannedRows{byText: tc.rows})
			if _, got := logs.Find(nodeMetricsMissing); got != tc.wantError {
				t.Errorf("报错 = %v，要 %v", got, tc.wantError)
			}
			if _, got := logs.Find(nodeMetricsNever); got != tc.wantSkip {
				t.Errorf("说明还没有节点指标 = %v，要 %v", got, tc.wantSkip)
			}
		})
	}
}

// 近期的查询照常时不多查一次「从前有没有」
func TestVerifyMetricsCollected_AsksEverOnlyWhenEmpty(t *testing.T) {
	loggertest.CaptureExport(t)
	client := &cannedRows{byText: map[string][][]any{"INTERVAL " + metricsCollectedWindow: {{"node_load1"}}}}
	VerifyMetricsCollected(context.Background(), client)
	for _, q := range client.queries {
		if strings.Contains(q, nodeMetricsEverQuery) {
			t.Errorf("近期有数据还查了从前：%s", q)
		}
	}
}
