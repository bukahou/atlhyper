package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// 「查得下去」的几种情形：Agent 按指令的动作与子动作给真实形状的结果，工具由测试按固定的步骤调（不经模型）

// scriptedAgent 按「动作/子动作」回放的 Agent；没写的动作回失败，记下收到的每条指令
type scriptedAgent struct {
	mu     sync.Mutex
	reqs   []*model.CreateCommandRequest
	answer func(req *model.CreateCommandRequest) (any, error)
}

func (a *scriptedAgent) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reqs = append(a.reqs, req)
	v, err := a.answer(req)
	if err != nil {
		return &command.Result{Success: false, Code: command.CodeNotFound, Error: err.Error()}, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return &command.Result{Success: true, Output: string(b)}, nil
}

// callDig 按工具名与参数调一次，结果解析成表
func callDig(t *testing.T, d Deps, name, params string) map[string]any {
	t.Helper()
	out, err := digRaw(d, name, params)
	if err != nil {
		t.Fatalf("%s %s：%v", name, params, err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%s 的结果不是 JSON：%v：%s", name, err, out)
	}
	return got
}

func digRaw(d Deps, name, params string) (string, error) {
	reg := toolkit.NewRegistry()
	d.ToolTimeout = time.Second
	Register(reg, d)
	return execTool(context.Background(), reg, "c1", allowEverything, name, params)
}

var digAt = time.Date(2026, 12, 25, 3, 0, 0, 0, time.UTC)

// spanAt 一段：从整条链路开始后 offset 毫秒起，花 ms 毫秒
func spanAt(id, parent, service, kind, op string, offset, ms float64) apm.Span {
	return apm.Span{TraceId: "t-login", SpanId: id, ParentSpanId: parent, ServiceName: service, SpanKind: kind, SpanName: op, Operation: op,
		Timestamp: digAt.Add(time.Duration(offset * float64(time.Millisecond))), DurationMs: ms, Duration: int64(ms * 1e6), StatusCode: "Unset",
		Resource: apm.SpanResource{NamespaceName: "shop", PodName: service + "-7c9f-abcde", NodeName: "node-1", ServiceVersion: "1.4.2"}}
}

func dbSpan(id, parent, service, op, table string, offset, ms float64) apm.Span {
	s := spanAt(id, parent, service, apm.SpanKindClient, op+" "+table, offset, ms)
	s.DB = &apm.SpanDB{System: "mysql", Name: "shop", Operation: op, Table: table, Statement: "SELECT * FROM " + table + " WHERE email = 'alice@example.com'"}
	s.Resource.NamespaceName, s.Resource.PodName = "shop", service+"-7c9f-abcde"
	return s
}

func traceOf(spans ...apm.Span) *apm.TraceDetail {
	d := &apm.TraceDetail{TraceId: spans[0].TraceId, SpanCount: len(spans), Spans: apm.LayoutSpans(spans)}
	services := map[string]bool{}
	for _, s := range spans {
		d.DurationMs = max(d.DurationMs, s.DurationMs)
		services[s.ServiceName] = true
	}
	d.ServiceCount = len(services)
	return d
}

// loginInProcess 登录慢在进程自己身上：13 段、1501 毫秒，数据库每次十几毫秒，剩下的都在算密码（没有单独的段）
func loginInProcess() *apm.TraceDetail {
	gw := spanAt("gw", "", "gateway", apm.SpanKindServer, "POST /login", 0, 1501)
	out := spanAt("out", "gw", "gateway", apm.SpanKindClient, "POST /login", 2, 1497)
	out.Peer = &apm.SpanPeer{Service: "auth"}
	spans := []apm.Span{gw, out, spanAt("in", "out", "auth", apm.SpanKindServer, "POST /login", 4, 1490),
		dbSpan("u", "in", "auth", "SELECT", "users", 6, 12), dbSpan("r", "in", "auth", "SELECT", "roles", 20, 9)}
	for i := range 8 {
		spans = append(spans, dbSpan(fmt.Sprintf("s%d", i), "in", "auth", "SELECT", "settings", 1400+float64(i)*5, 4))
	}
	return traceOf(spans...)
}

// loginInDatabase 同一个接口偶尔的一次：一条查询花了 878 毫秒
func loginInDatabase() *apm.TraceDetail {
	return traceOf(spanAt("in", "", "auth", apm.SpanKindServer, "POST /login", 0, 1120),
		dbSpan("u", "in", "auth", "SELECT", "users", 5, 878), dbSpan("r", "in", "auth", "SELECT", "roles", 890, 11))
}
