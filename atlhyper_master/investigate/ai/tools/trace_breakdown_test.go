package tools

import (
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// probeTraffic 有人在持续请求 /crash：带不带上一段、报的程序名、来源地址都数得出来
func probeTraffic(req *model.CreateCommandRequest) (any, error) {
	switch req.Params["sub_action"] {
	case command.TraceRequestBreakdown:
		return apm.RequestBreakdown{Requests: 400, Errors: 392, NoParent: 360, CallersOf: 40,
			Callers: []apm.RequestCaller{{Namespace: "shop", Name: "gateway", Requests: 40, Errors: 32}},
			Fields: []apm.RequestBreakdownField{
				{Field: apm.BreakdownOperation, Values: []apm.RequestBreakdownValue{{Value: "GET /crash", Requests: 400, Errors: 392, P95Ms: 3, MaxMs: 40}}},
				{Field: apm.BreakdownClient, Values: []apm.RequestBreakdownValue{{Value: "curl/8.5.0", Requests: 360, Errors: 360}, {Value: "", Requests: 40, Errors: 32}}},
				{Field: apm.AttrClientAddress.Name, Values: []apm.RequestBreakdownValue{{Value: "10.244.3.9", Requests: 360, Errors: 360}, {Value: "203.0.113.8", Requests: 30}, {Value: "192.168.1.11", Requests: 10}}},
			}}, nil
	case command.TraceCorrelations:
		return apm.CorrelationResult{Mode: apm.CorrelationModeLatency, ForegroundCount: 3, BackgroundCount: 60, LowSample: true, ThresholdMs: 812.5,
			Items: []apm.CorrelationItem{{Field: "client.address", Value: "203.0.113.8", FgCount: 3, BgCount: 6, FgRatio: 1, BgRatio: 0.1},
				{Field: "url.path", Value: "/orders/8f14e45f-ceea-467f-a8ae-3c5a9d1b2c3d", FgCount: 2, BgCount: 2, FgRatio: 0.6667, BgRatio: 0.0333}}}, nil
	}
	return nil, errors.New("没有这种查询")
}

func trafficDeps() (Deps, *scriptedAgent) {
	agent := &scriptedAgent{answer: probeTraffic}
	snap := &cluster.ClusterSnapshot{
		Pods:  []cluster.Pod{{Summary: cluster.PodSummary{Name: "loadtest-1", Namespace: "tools"}, Status: cluster.PodStatus{PodIP: "10.244.3.9", HostIP: "192.168.1.11"}}},
		Nodes: []cluster.Node{{Summary: cluster.NodeSummary{Name: "node-1"}, Addresses: cluster.NodeAddresses{InternalIP: "192.168.1.11"}}},
	}
	return Deps{Commands: agent, Snapshots: fakeSnaps{snap}}, agent
}

// 「谁在持续请求 /crash」：答得出九成是一个 Pod 用 curl 直接发的，一成从网关来；集群外的地址不给原文
func TestBreakdown_WhoIsCalling(t *testing.T) {
	d, agent := trafficDeps()
	const params = `{"service":"crash-probe","namespace":"shop","operation":"GET /crash","breakdown":"callers","since":"3h"}`
	got := callDig(t, d, "query_traces", params)
	q := agent.reqs[0].Params
	if q["service"] != "crash-probe" || q["namespace"] != "shop" || q["operation"] != "GET /crash" || q["since"] != "3h" {
		t.Errorf("条件没有都交给 Agent：%v", q)
	}
	if c := firstOf(t, got, "callers"); c["service"] != "shop/gateway" || c["requests"] != 40.0 || got["noParentPct"] != 90.0 {
		t.Errorf("上一段是谁：%v，没有上一段的 %v", c, got["noParentPct"])
	}
	by := got["by"].(map[string]any)
	if c := firstOf(t, by, apm.BreakdownClient); c["value"] != "curl/8.5.0" || c["sharePct"] != 90.0 {
		t.Errorf("程序名：%v", c)
	}
	from := by[apm.AttrClientAddress.Name].([]any)
	if a := from[0].(map[string]any); a["is"] != "Pod tools/loadtest-1" || a["sharePct"] != 90.0 {
		t.Errorf("来源地址认到 Pod：%v", a)
	}
	if a := from[2].(map[string]any); !strings.Contains(a["is"].(string), "节点 node-1") {
		t.Errorf("来源地址认到节点：%v", a)
	}
	out, _ := digRaw(d, "query_traces", params)
	if strings.Contains(out, "203.0.113.8") || !strings.Contains(out, "集群外的地址 1") {
		t.Errorf("集群外的地址不给原文：%s", out)
	}
}

// 慢请求差在哪：与链路页同一条子动作、同样的百分比；样本太少写明只当线索；路径里的编号折掉、地址不给原文
func TestBreakdown_SlowRequests(t *testing.T) {
	d, agent := trafficDeps()
	got := callDig(t, d, "query_traces", `{"service":"auth","breakdown":"slow"}`)
	if q := agent.reqs[0].Params; q["sub_action"] != command.TraceCorrelations || q["mode"] != apm.CorrelationModeLatency {
		t.Errorf("要用链路页那一条：%v", q)
	}
	if got["matched"] != 3.0 || got["requests"] != 60.0 || got["slowOverMs"] != 812.5 || !strings.Contains(got["note"].(string), "只有 3 个") {
		t.Errorf("合计与样本：%v", got)
	}
	first := firstOf(t, got, "differences")
	if first["matchedPct"] != 100.0 || first["allPct"] != 10.0 || first["value"] != "集群外的地址 1" {
		t.Errorf("第一条：%v", first)
	}
	if second := got["differences"].([]any)[1].(map[string]any); second["value"] != "/orders/{id}" {
		t.Errorf("路径里的编号要折掉：%v", second)
	}
}

// 没有请求、没有慢的分开说；没给服务退回参数；breakdown 与列链路用同一项权限
func TestBreakdown_EmptyAndInvalid(t *testing.T) {
	empty := Deps{Commands: &scriptedAgent{answer: func(req *model.CreateCommandRequest) (any, error) {
		if req.Params["sub_action"] == command.TraceRequestBreakdown {
			return apm.RequestBreakdown{}, nil
		}
		return apm.CorrelationResult{BackgroundCount: 20}, nil
	}}}
	if got := callDig(t, empty, "query_traces", `{"service":"auth","breakdown":"callers"}`); got["by"] != nil || !strings.Contains(got["note"].(string), "没有收到请求") {
		t.Errorf("没有请求：%v", got)
	}
	if got := callDig(t, empty, "query_traces", `{"service":"auth","breakdown":"failed"}`); !strings.Contains(got["note"].(string), "没有失败的请求") {
		t.Errorf("没有失败的：%v", got)
	}
	d, _ := trafficDeps()
	if _, err := digRaw(d, "query_traces", `{"breakdown":"callers"}`); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Errorf("没给服务：%v", err)
	}
	reg := toolkit.NewRegistry()
	Register(reg, d)
	tool, _ := reg.Lookup("query_traces")
	if r, err := tool.Resolve([]byte(`{"service":"auth","breakdown":"callers"}`)); err != nil || r.Case.Access.Permission != toolkit.PermTracesRead {
		t.Errorf("权限：%+v %v", r, err)
	}
}
