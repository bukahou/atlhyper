package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/testtools"
)

// traceStore 一组链路：按编号给详情，列表按给的顺序
func traceStore(traces ...*apm.TraceDetail) *scriptedAgent {
	return &scriptedAgent{answer: func(req *model.CreateCommandRequest) (any, error) {
		for _, tr := range traces {
			if req.Action == command.ActionQueryTraceDetail && req.Params["trace_id"] == tr.TraceId {
				return tr, nil
			}
		}
		if req.Action == command.ActionQueryTraces {
			list := []apm.TraceSummary{}
			for _, tr := range traces {
				list = append(list, apm.TraceSummary{TraceId: tr.TraceId, DurationMs: tr.DurationMs, SpanCount: tr.SpanCount})
			}
			return list, nil
		}
		return nil, fmt.Errorf("trace not found: %v", req.Params["trace_id"])
	}}
}

func firstOf(t *testing.T, got map[string]any, field string) map[string]any {
	t.Helper()
	list, _ := got[field].([]any)
	if len(list) == 0 {
		t.Fatalf("没有 %s：%v", field, got)
	}
	return list[0].(map[string]any)
}

// 登录变慢（时间花在进程自己身上）：打开链路看得到最多的一处是 auth 自己的进程，数据库只占几十毫秒
func TestOpenTrace_TimeInProcess(t *testing.T) {
	got := callDig(t, Deps{Commands: traceStore(loginInProcess())}, "query_traces", `{"trace_id":"t-login"}`)
	most := firstOf(t, got, "timeSpent")
	if most["where"] != "process" || most["service"] != "auth" || most["ms"].(float64) < 1400 {
		t.Errorf("时间花得最多的一处：%v", most)
	}
	slowest, _ := got["slowest"].(map[string]any)
	if slowest["service"] != "shop/auth" || slowest["operation"] != "POST /login" || slowest["ownMs"].(float64) < 1400 {
		t.Errorf("最慢的一段：%v", slowest)
	}
	db := 0.0
	repeated := false
	for _, p := range got["timeSpent"].([]any) {
		if p := p.(map[string]any); p["where"] == "database" {
			db += p["ms"].(float64)
		}
	}
	for _, s := range got["segments"].([]any) {
		if s := s.(map[string]any); s["times"] == 8.0 && s["slowestOnceMs"] == 4.0 {
			repeated = true
		}
	}
	if db != 53 {
		t.Errorf("数据库一共 %v 毫秒，应为 53", db)
	}
	if !repeated {
		t.Errorf("连着重复的 8 次查询没有合成一行：%v", got["segments"])
	}
	if run := firstOf(t, got, "runsOn"); run["pod"] != "gateway-7c9f-abcde" || run["version"] != "1.4.2" {
		t.Errorf("跑在哪个 Pod：%v", run)
	}
}

// 偶尔很慢的一次（一条查询 878 毫秒）：按最慢的排得出来，打开后看得到慢在数据库；语句原文不给，只说有
func TestOpenTrace_OnceSlowInDatabase(t *testing.T) {
	agent := traceStore(loginInDatabase())
	d := Deps{Commands: agent}
	callDig(t, d, "query_traces", `{"service":"auth","operation":"POST /login","sort":"slowest"}`)
	if got := agent.reqs[0].Params["sort"]; got != command.TraceSortDurationDesc {
		t.Errorf("最慢的在前没有交给 Agent：%v", agent.reqs[0].Params)
	}
	out, err := digRaw(d, "query_traces", `{"trace_id":"t-login"}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "alice@example.com") {
		t.Errorf("语句的原文出现在结果里：%s", out)
	}
	got := callDig(t, d, "query_traces", `{"trace_id":"t-login"}`)
	if most := firstOf(t, got, "timeSpent"); most["where"] != "database" || most["peer"] != "mysql:shop" || most["ms"] != 889.0 {
		t.Errorf("时间花得最多的一处：%v", most)
	}
	slowest, _ := got["slowest"].(map[string]any)
	database, _ := slowest["database"].(map[string]any)
	if slowest["durationMs"] != 878.0 || database["table"] != "users" || database["operation"] != "SELECT" || database["statementWithheld"] != true {
		t.Errorf("最慢的一段：%v", slowest)
	}
}

// 段很多：先给最费时的一条路与出错的，裁掉的写明几段、一共多久
func TestOpenTrace_ManySegments(t *testing.T) {
	spans := []apm.Span{spanAt("gw", "", "gateway", apm.SpanKindServer, "GET /home", 0, 3000)}
	for i := range 52 {
		s := spanAt(fmt.Sprintf("c%d", i), "gw", "gateway", apm.SpanKindClient, fmt.Sprintf("GET /part/%d", i), float64(i)*10, 5)
		if i == 3 {
			s.StatusCode, s.StatusMessage, s.DurationMs = apm.StatusCodeError, strings.Repeat("坏", 500), 1
		}
		spans = append(spans, s)
	}
	for i := range 10 { // 等的对象多过列得下的
		s := spanAt(fmt.Sprintf("p%d", i), "gw", "gateway", apm.SpanKindClient, "GET /peer", 550+float64(i), 1)
		s.Peer = &apm.SpanPeer{Service: fmt.Sprintf("peer-%d", i)}
		spans = append(spans, s)
	}
	spans = append(spans, spanAt("slow", "gw", "gateway", apm.SpanKindInternal, "rank", 600, 2300))
	got := callDig(t, Deps{Commands: traceStore(traceOf(spans...))}, "query_traces", `{"trace_id":"t-login"}`)
	segments := got["segments"].([]any)
	ops, failed := map[string]bool{}, ""
	for _, s := range segments {
		s := s.(map[string]any)
		ops[s["operation"].(string)] = true
		if e, ok := s["error"].(string); ok {
			failed = e
		}
	}
	if len(segments) != maxTraceSegments || !ops["GET /home"] || !ops["rank"] {
		t.Errorf("%d 行，%v", len(segments), ops)
	}
	if n := len([]rune(failed)); n == 0 || n > maxTraceErrorRunes+1 {
		t.Errorf("出错的一段没留下，或信息没截短：%d 个字", n)
	}
	if omitted, _ := got["omitted"].(map[string]any); omitted["segments"] != 25.0 || got["placesOmitted"] != 4.0 {
		t.Errorf("裁掉多少没写对：%v", got["omitted"])
	}
}

// 测试工具名单命名空间里的段去掉；一段不剩时与没有这条链路同样回答
func TestOpenTrace_HidesTestTools(t *testing.T) {
	d := loginInDatabase()
	for i := range d.Spans[1:] {
		d.Spans[i+1].Resource.NamespaceName = "tools"
	}
	reg := toolkit.NewRegistry()
	Register(reg, Deps{Commands: traceStore(d)})
	tool, _ := reg.Lookup("query_traces")
	call := func(namespaces ...string) (string, error) {
		inv := testInvocation()
		inv.Hidden = testtools.List{Namespaces: namespaces}
		return tool.Call(toolkit.WithInvocation(context.Background(), inv), "c1", allowEverything, []byte(`{"trace_id":"t-login"}`))
	}
	if out, err := call("tools"); err != nil || strings.Contains(out, "users") || !strings.Contains(out, `"spans":1`) {
		t.Errorf("名单里的段还在：%s %v", out, err)
	}
	if _, err := call("tools", "shop"); !errors.Is(err, toolkit.ErrNotFound) {
		t.Errorf("整条都在名单里：%v", err)
	}
}

// 没有这条链路与查失败分开
func TestOpenTrace_NotFoundIsNotFailure(t *testing.T) {
	if _, err := digRaw(Deps{Commands: traceStore()}, "query_traces", `{"trace_id":"none"}`); !errors.Is(err, toolkit.ErrNotFound) {
		t.Errorf("没有这条链路：%v", err)
	}
	broken := &recordingRunner{result: &command.Result{Success: false, Code: command.CodeTimeout, Error: "timeout"}}
	if _, err := digRaw(Deps{Commands: broken}, "query_traces", `{"trace_id":"none"}`); err == nil || errors.Is(err, toolkit.ErrNotFound) {
		t.Errorf("查询超时不能说成没有：%v", err)
	}
}

// 打开链路在对话与 MCP 两条通道上结果一样
func TestOpenTrace_ChatAndMCP(t *testing.T) {
	reg := toolkit.NewRegistry()
	Register(reg, Deps{Commands: traceStore(loginInProcess())})
	onChatAndMCP(t, reg, "query_traces", `{"trace_id":"t-login"}`, func(t *testing.T, got map[string]any) {
		if got["spans"] != 13.0 || got["durationMs"] != 1501.0 {
			t.Errorf("%v", got)
		}
	})
}
