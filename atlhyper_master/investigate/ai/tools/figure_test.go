package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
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
		res, err := tool.Call(toolkit.WithInvocation(context.Background(), testInvocation()), "c1", all, []byte(args))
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
	if _, err := tool.Call(toolkit.WithInvocation(context.Background(), testInvocation()), "c1", onlyMetrics, []byte(`{"kind":"chain","incident_id":"inc-1"}`)); !errors.Is(err, toolkit.ErrPermissionDenied) {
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
	res, err := tool.Call(toolkit.WithInvocation(context.Background(), testInvocation()), "c1", all, []byte(`{"kind":"trace","trace_id":"abc123"}`))
	if err != nil {
		t.Fatal(err)
	}
	fm, raw, ok := toolkit.SplitFigure(res)
	var f model.Figure
	if !ok || json.Unmarshal(raw, &f) != nil || f.Kind != "trace" || f.Trace == nil || len(f.Trace.Spans) != 2 || !strings.Contains(fm, "1640") {
		t.Fatalf("瀑布图：%q %s", fm, raw)
	}
	onlyAIOps := func(p string) bool { return p == toolkit.PermAIOpsRead }
	if _, err := tool.Call(toolkit.WithInvocation(context.Background(), testInvocation()), "c1", onlyAIOps, []byte(`{"kind":"trace","trace_id":"abc123"}`)); !errors.Is(err, toolkit.ErrPermissionDenied) {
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
		res, err := tool.Call(toolkit.WithInvocation(context.Background(), testInvocation()), "c1", allow, []byte(args))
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

// 放图后交回给模型的确认与没数据时的报错，用能直接写进正文的名称，不带 metric 的内部写法（如 slo.error_rate）
func TestFigureTool_ConfirmationUsesDisplayNames(t *testing.T) {
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	snap := &cluster.ClusterSnapshot{
		Routes: cluster.HostRoutesFrom(map[string][]string{"shop.example.com": {"shop/web"}}),
		OTel: &cluster.OTelSnapshot{
			NodeMetricsSeries: []cluster.NodeMetricsTimeSeries{{NodeName: "worker-1", Points: []cluster.NodeMetricsPoint{{Timestamp: at, MemPct: 71, CPUPct: 12}}}},
			SLOTimeSeries:     []cluster.SLOServiceTimeSeries{{ServiceName: "shop/web", Points: []cluster.SLOTimePoint{{Timestamp: at, RPS: 3}}}},
			APMTimeSeries:     []cluster.APMServiceTimeSeries{{ServiceName: "checkout", Namespace: "shop", Points: []cluster.APMTimePoint{{Timestamp: at, P95Ms: 120}}}},
		}}
	pods := &fakePodSeries{view: &model.PodSeriesView{Unit: "bytes", Points: []model.PodSeriesPoint{{At: "2026-12-01T03:00:00Z", Value: 3e8, Max: 3e8}}}}
	tool := figureTool(fakeChains{}, fakeSnaps{snap}, Deps{Pods: pods})
	all := func(string) bool { return true }
	cases := []struct{ args, want string }{
		{`{"kind":"series","metric":"slo.error_rate","entity_key":"shop.example.com"}`, "错误率"},
		{`{"kind":"series","metric":"node.cpu","entity_key":"_cluster/node/worker-1"}`, "CPU 使用率"},
		{`{"kind":"series","metric":"node.memory","entity_key":"_cluster/node/worker-1"}`, "内存使用率"},
		{`{"kind":"series","metric":"service.p95","entity_key":"shop/service/checkout"}`, "P95 延迟"},
		{`{"kind":"series","metric":"pod.memory","entity_key":"shop/pod/web-1"}`, "内存"},
	}
	for _, c := range cases {
		res, err := tool.Call(toolkit.WithInvocation(context.Background(), testInvocation()), "c1", all, []byte(c.args))
		if err != nil {
			t.Fatalf("%s：%v", c.args, err)
		}
		msg, _, _ := toolkit.SplitFigure(res)
		if !strings.Contains(msg, c.want) || containsMetricName(msg) {
			t.Errorf("%s 的确认：%q（要写「%s」，不带内部名字）", c.args, msg, c.want)
		}
	}
	_, err := tool.Call(toolkit.WithInvocation(context.Background(), testInvocation()), "c1", all, []byte(`{"kind":"series","metric":"node.cpu","entity_key":"_cluster/node/worker-9"}`))
	if err == nil || containsMetricName(err.Error()) {
		t.Errorf("没有数据时的报错也不带内部名字：%v", err)
	}
}

// 每种曲线都有正文里的叫法与看的权限
func TestFigureMetrics_NamesAndPermissionsCoverEnum(t *testing.T) {
	tool := figureTool(fakeChains{}, fakeSnaps{}, Deps{})
	var schema struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(tool.InputSchema(), &schema); err != nil {
		t.Fatal(err)
	}
	metrics := schema.Properties["metric"].Enum
	if len(metrics) == 0 {
		t.Fatal("metric 没有枚举")
	}
	for _, m := range metrics {
		if figureMetricNames[m] == "" || !figureMetricHasCase(m) {
			t.Errorf("%s 缺叫法或权限", m)
		}
	}
}

func containsMetricName(s string) bool {
	for _, m := range []string{"node.memory", "node.cpu", "service.p95", "pod.memory", "slo.error_rate"} {
		if strings.Contains(s, m) {
			return true
		}
	}
	return false
}

// figureMetricHasCase 这种曲线在用法表里有自己的一条（权限与网关同名接口一致）
func figureMetricHasCase(metric string) bool {
	for _, c := range figureCases {
		if c.When["metric"] == metric {
			return true
		}
	}
	return false
}
