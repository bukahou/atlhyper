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
	"AtlHyper/model_v3/command"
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
	tool := figureTool(fakeChains{}, fakeSnaps{snap}, Deps{})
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

type fakeCommands struct{ output string }

func (f fakeCommands) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	if req.Action != command.ActionQueryTraceDetail || req.Params["trace_id"] != "abc123" {
		return &command.Result{Success: false, Error: "unexpected"}, nil
	}
	return &command.Result{Success: true, Output: f.output}, nil
}

func TestFigureTool_Trace(t *testing.T) {
	detail := `{"traceId":"abc123","durationMs":1640,"serviceCount":3,"spanCount":2,"spans":[{"spanId":"s1"},{"spanId":"s2"}]}`
	tool := figureTool(fakeChains{}, fakeSnaps{}, Deps{Commands: fakeCommands{output: detail}})
	all := func(string) bool { return true }
	res, err := tool.Call(context.Background(), "c1", all, []byte(`{"kind":"trace","trace_id":"abc123"}`))
	if err != nil {
		t.Fatal(err)
	}
	fm, raw, ok := toolkit.SplitFigure(res)
	var f model.Figure
	if !ok || json.Unmarshal(raw, &f) != nil || f.Kind != "trace" || f.Trace == nil || len(f.Trace.Spans) != 2 || !strings.Contains(fm, "1640") {
		t.Fatalf("瀑布图：%q %s", fm, raw)
	}
	onlyAIOps := func(p string) bool { return p == toolkit.PermAIOpsRead }
	if _, err := tool.Call(context.Background(), "c1", onlyAIOps, []byte(`{"kind":"trace","trace_id":"abc123"}`)); !errors.Is(err, toolkit.ErrPermissionDenied) {
		t.Errorf("瀑布图要 traces.read：%v", err)
	}
}

// 回答里的曲线四种来源都能画：Pod 内存（经 Agent 的 kubelet 统计）、入口错误率（快照每分钟一点，域名有几个后端时按请求量加权）；
// 各按读同一份数据的接口的权限
func TestFigureTool_PodMemoryAndSLOErrorRate(t *testing.T) {
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	snap := &cluster.ClusterSnapshot{
		Routes: cluster.HostRoutesFrom(map[string][]string{"shop.example.com": {"shop/web", "shop/api"}}),
		OTel: &cluster.OTelSnapshot{SLOTimeSeries: []cluster.SLOServiceTimeSeries{
			{ServiceName: "shop/web", Points: []cluster.SLOTimePoint{{Timestamp: at, RPS: 3, ErrorRate: 0}}},
			{ServiceName: "shop/api", Points: []cluster.SLOTimePoint{{Timestamp: at, RPS: 1, ErrorRate: 8}}},
		}}}
	pods := &fakePodSeries{view: &model.PodSeriesView{Unit: "bytes", Points: []model.PodSeriesPoint{{At: "2026-12-01T03:00:00Z", Value: 3e8, Max: 3e8}}}}
	tool := figureTool(fakeChains{}, fakeSnaps{snap}, Deps{Pods: pods})
	all := func(string) bool { return true }
	series := func(args string, allow toolkit.PermissionCheck) (*model.FigureSeries, error) {
		res, err := tool.Call(context.Background(), "c1", allow, []byte(args))
		if err != nil {
			return nil, err
		}
		_, raw, _ := toolkit.SplitFigure(res)
		var f model.Figure
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatal(err)
		}
		return f.Series, nil
	}
	s, err := series(`{"kind":"series","metric":"pod.memory","entity_key":"shop/pod/web-1"}`, all)
	if err != nil || s.Unit != "bytes" || len(s.Points) != 1 || s.Points[0].Value != 3e8 || s.Entity.Name != "web-1" {
		t.Errorf("Pod 内存：%+v %v", s, err)
	}
	s, err = series(`{"kind":"series","metric":"slo.error_rate","entity_key":"shop/ingress/api"}`, all)
	if err != nil || s.Unit != "percent" || len(s.Points) != 1 || s.Points[0].Value != 8 {
		t.Errorf("入口错误率（按后端服务）：%+v %v", s, err)
	}
	s, err = series(`{"kind":"series","metric":"slo.error_rate","entity_key":"shop.example.com"}`, all)
	if err != nil || len(s.Points) != 1 || s.Points[0].Value != 2 || s.Entity.Name != "shop.example.com" {
		t.Errorf("入口错误率（按域名，几个后端按请求量加权）：%+v %v", s, err)
	}
	onlyMetrics := func(p string) bool { return p == PermMetricsRead }
	if _, err := series(`{"kind":"series","metric":"slo.error_rate","entity_key":"shop/ingress/api"}`, onlyMetrics); !errors.Is(err, toolkit.ErrPermissionDenied) {
		t.Errorf("入口错误率要 slo.read：%v", err)
	}
	if _, err := series(`{"kind":"series","metric":"pod.memory","entity_key":"shop/pod/web-1"}`, onlyMetrics); err != nil {
		t.Errorf("Pod 内存要 metrics.read：%v", err)
	}
}
