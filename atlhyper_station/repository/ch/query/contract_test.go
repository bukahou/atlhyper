package query

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/common/logger/loggertest"
	"AtlHyper/model/cluster"
)

func TestDiff(t *testing.T) {
	tests := []struct {
		name     string
		actual   []string
		expected []string
		want     []string
	}{
		{"全部符合", []string{"Server", "Client"}, []string{"Server", "Client", "Internal"}, nil},
		{"出现旧版格式", []string{"SPAN_KIND_SERVER", "Client"}, []string{"Server", "Client"}, []string{"SPAN_KIND_SERVER"}},
		{"大小写视为不同", []string{"info"}, []string{"INFO"}, []string{"info"}},
		{"实际为空", nil, []string{"INFO"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := diff(tt.actual, tt.expected); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("diff() = %v, want %v", got, tt.want)
			}
		})
	}
}

// 第一次自检照给的时间等：采集节点的部件在本程序之后才起来的，一启动就查会把「还没送到」报成「没有采」。没给就马上查
func TestRunEnumContractChecks_FirstCheckWaits(t *testing.T) {
	for _, tc := range []struct {
		name  string
		delay time.Duration
		want  bool // 停下来之前查过没有
	}{
		{"不等", 0, true},
		{"等的时间到了", time.Millisecond, true},
		{"还没到时间就停了", time.Hour, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loggertest.CaptureExport(t)
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			client := &querytest.CannedRows{Fail: errors.New("没有连上")}
			RunEnumContractChecks(ctx, client, ContractObjects{}, tc.delay, 0)
			if got := len(client.Queries) > 0; got != tc.want {
				t.Errorf("查过 = %v，要 %v", got, tc.want)
			}
		})
	}
}

// TestEnumContracts_Registered 保证三类契约都已登记（新增信号源时同步更新此处）。
func TestEnumContracts_Registered(t *testing.T) {
	want := map[string]bool{
		"otel_traces.SpanKind":   false,
		"otel_traces.StatusCode": false,
		"otel_logs.SeverityText": false,
	}
	for _, c := range enumContracts {
		key := c.table + "." + c.column
		if _, ok := want[key]; ok {
			want[key] = true
		}
		if len(c.expected) == 0 {
			t.Errorf("%s 的预期集合为空", key)
		}
	}
	for k, seen := range want {
		if !seen {
			t.Errorf("契约 %s 未登记", k)
		}
	}
}

func TestUnmatchedNodes(t *testing.T) {
	nodes := []cluster.Node{querytest.ClusterNode("node-2", "10.0.0.1"), querytest.ClusterNode("node-3", "10.0.0.2")}
	cases := []struct {
		name    string
		hostIDs []string
		want    []string
	}{
		{"按节点名全部对上", []string{"node-2", "node-3"}, nil},
		{"按 IP 全部对上", []string{"10.0.0.1", "10.0.0.2"}, nil},
		{"部分节点没有主机指标", []string{"node-2"}, []string{"node-3"}},
		{"全部对不上（标识写法变了）", []string{"node-a", "node-b"}, []string{"node-2", "node-3"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := unmatchedNodes(nodes, c.hostIDs); !slices.Equal(got, c.want) {
				t.Errorf("unmatchedNodes(%v) = %v, want %v", c.hostIDs, got, c.want)
			}
		})
	}
}
