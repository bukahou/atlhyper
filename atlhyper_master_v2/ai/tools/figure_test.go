package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

type fakeChains struct{}

func (fakeChains) GetIncidentChain(_ context.Context, id string, _ time.Time) (*model.IncidentChain, error) {
	if id != "inc-1" {
		return nil, model.ErrIncidentNotFound
	}
	return &model.IncidentChain{IncidentID: id, Lanes: []model.ChainLane{{Key: "lane-a"}}}, nil
}

type fakeSnaps struct{ snap *cluster.ClusterSnapshot }

func (f fakeSnaps) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return f.snap, nil }

func TestFigureTool(t *testing.T) {
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{NodeMetricsSeries: []cluster.NodeMetricsTimeSeries{
		{NodeName: "worker-1", Points: []cluster.NodeMetricsPoint{{Timestamp: at, MemPct: 71, CPUPct: 12}}},
	}}}
	tool := figureTool(fakeChains{}, fakeSnaps{snap})
	all := func(string) bool { return true }
	call := func(args string) (*model.Figure, string, error) {
		res, err := tool.Call(context.Background(), "c1", all, []byte(args))
		if err != nil {
			return nil, "", err
		}
		fm, raw, ok := toolkit.SplitFigure(res)
		if !ok {
			t.Fatalf("不是带图的结果：%s", res)
		}
		var f model.Figure
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatal(err)
		}
		return &f, fm, nil
	}

	f, fm, err := call(`{"kind":"chain","incident_id":"inc-1"}`)
	if err != nil || f.Kind != "chain" || f.Chain == nil || f.Chain.IncidentID != "inc-1" || !strings.Contains(fm, "inc-1") {
		t.Errorf("故障链：%+v %q %v", f, fm, err)
	}
	f, _, err = call(`{"kind":"series","metric":"node.cpu","entity_key":"_cluster/node/worker-1"}`)
	if err != nil || f.Series == nil || f.Series.Unit != "percent" || len(f.Series.Points) != 1 || f.Series.Points[0].Value != 12 || f.Series.Entity.Name != "worker-1" {
		t.Errorf("节点 CPU：%+v %v", f, err)
	}
	if _, _, err := call(`{"kind":"series","metric":"service.p95","entity_key":"shop/service/checkout"}`); err == nil {
		t.Error("快照里没有的曲线要报错")
	}
	if _, _, err := call(`{"kind":"chain"}`); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Errorf("缺事件编号：%v", err)
	}
	// 权限按图的种类：只有 metrics.read 的人看不了故障链
	onlyMetrics := func(p string) bool { return p == PermMetricsRead }
	if _, err := tool.Call(context.Background(), "c1", onlyMetrics, []byte(`{"kind":"chain","incident_id":"inc-1"}`)); !errors.Is(err, toolkit.ErrPermissionDenied) {
		t.Errorf("故障链要 aiops.read：%v", err)
	}
}
