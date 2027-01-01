package tools

import (
	"context"
	"encoding/json"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

type noReadings struct{ total, online int }

func (noReadings) ListNodeMetricsViews(context.Context, string) ([]model.NodeMetricsView, error) {
	return []model.NodeMetricsView{}, nil
}

func (n noReadings) GetInfraSummary(context.Context, string) (*model.InfraSummary, error) {
	return &model.InfraSummary{NodeUsage: model.NodeUsage{TotalNodes: &n.total, OnlineNodes: &n.online}}, nil
}

// 一台节点都没有读数：明说没有节点读数，平均给空，⛔ 不给 0%；点名问一台时也一样，不说成「没有这个节点」
func TestQueryNodes_NoReadings(t *testing.T) {
	for _, name := range []string{"", "node-1"} {
		out, err := queryNodes(context.Background(), noReadings{total: 3, online: 2}, "c1", name)
		if err != nil {
			t.Fatalf("%q：%v", name, err)
		}
		var got struct {
			Note    string            `json:"note"`
			Nodes   []json.RawMessage `json:"nodes"`
			Summary map[string]any    `json:"summary"`
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatal(err)
		}
		if got.Note != noNodeReadings || got.Nodes == nil || len(got.Nodes) != 0 {
			t.Errorf("要说没有节点读数：%s", out)
		}
		for _, k := range []string{"avgCpuPct", "avgMemPct", "maxCpuTemp"} {
			if v, ok := got.Summary[k]; !ok || v != nil {
				t.Errorf("%s 要是 null：%v", k, v)
			}
		}
		if got.Summary["totalNodes"] != 3.0 || got.Summary["onlineNodes"] != 2.0 {
			t.Errorf("有几台、几台在线照 K8s 的：%v", got.Summary)
		}
	}
}

type justInstalled struct{ noReadings }

func (justInstalled) ListNodeMetricsViews(context.Context, string) ([]model.NodeMetricsView, error) {
	return []model.NodeMetricsView{
		{NodeMetrics: metrics.NodeMetrics{NodeName: "node-1", Memory: metrics.NodeMemory{UsagePct: 60}, Pending: []string{metrics.SectionCPU}}},
		{NodeMetrics: metrics.NodeMetrics{NodeName: "node-2", CPU: metrics.NodeCPU{UsagePct: 12}, Memory: metrics.NodeMemory{UsagePct: 50}}},
	}, nil
}

// CPU 还没有数、没采到的给 null：给 0 会被当成一点没用
func TestQueryNodes_PendingCPUIsNull(t *testing.T) {
	out, err := queryNodes(context.Background(), justInstalled{noReadings{total: 2, online: 2}}, "c1", "")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Nodes []struct {
			Name    string   `json:"name"`
			CPUPct  *float64 `json:"cpuPct"`
			Pending bool     `json:"cpuPending"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got.Nodes) != 2 {
		t.Fatalf("%v %s", err, out)
	}
	if n := got.Nodes[0]; n.Name != "node-1" || n.CPUPct != nil || !n.Pending {
		t.Errorf("node-1 的 CPU 还没有数：%s", out)
	}
	if n := got.Nodes[1]; n.CPUPct == nil || *n.CPUPct != 12 || n.Pending {
		t.Errorf("node-2 照常：%s", out)
	}
}
