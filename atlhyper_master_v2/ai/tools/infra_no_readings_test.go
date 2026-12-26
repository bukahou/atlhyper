package tools

import (
	"context"
	"encoding/json"
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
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
