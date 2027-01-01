package observe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/services/genai"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// genaiOps 按子动作给 Agent 的结果
type genaiOps struct {
	out map[string]any
	err error
}

func (g *genaiOps) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	if g.err != nil {
		return nil, g.err
	}
	b, _ := json.Marshal(g.out[req.Params["sub_action"].(string)])
	return &command.Result{Success: true, Output: string(b)}, nil
}

func genaiFixture() map[string]any {
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	row := apm.GenAICallRow{TraceID: "t1", SpanID: "a", Service: "atlhyper-controller", Namespace: "atlhyper", Agent: apm.GenAIAgentInvestigate,
		StartedAt: at, DurationMs: 9000, WaitingModelMs: 8000, Rounds: 2, Tools: 1, Models: []string{"m"},
		Tokens: apm.GenAITokens{Input: 3000, CacheRead: 2000, Output: 300, Reasoning: 20}, ErrorTypes: []string{"rate_limited"}, FinishReasons: []string{"length"}, Failed: true,
		ToolUses: []apm.GenAIToolUse{{Name: "look", DurationsMs: []float64{100}, Errors: map[string]int{"tool_error": 1}, ResultChars: 0}, {Name: "list", DurationsMs: []float64{20}, ResultChars: 900, Sized: 1}}}
	agent := apm.GenAISpan{SpanID: "a", Name: "invoke_agent x", Operation: apm.GenAIOpInvokeAgent, Agent: apm.GenAIAgentInvestigate, StartedAt: at, DurationMs: 9000}
	chat := apm.GenAISpan{SpanID: "c", ParentSpanID: "a", Name: "chat m", Operation: apm.GenAIOpChat, Model: "m", StartedAt: at.Add(time.Second), DurationMs: 3000,
		Tokens: apm.GenAITokens{Input: 1000, Output: 20}, FinishReasons: []string{"stop"}, OutputMessages: "回答"}
	tool := apm.GenAISpan{SpanID: "tl", ParentSpanID: "a", Name: "execute_tool look", Operation: apm.GenAIOpExecuteTool, ToolName: "look", StartedAt: at.Add(5 * time.Second), DurationMs: 100, Failed: true, ErrorType: "tool_error"}
	spans := apm.GenAICallSpans{TraceID: "t1", Service: "atlhyper-controller", Namespace: "atlhyper", Spans: []apm.GenAISpan{agent, chat, tool}, ContentCaptured: true}
	earlier := row
	earlier.TraceID, earlier.StartedAt, earlier.Failed = "t0", at.Add(-time.Hour), false
	return map[string]any{
		command.TraceGenAICalls:   apm.GenAICallList{Calls: []apm.GenAICallRow{row, earlier}},
		command.TraceGenAIUses:    []apm.GenAIDailyUsage{{Day: at.Truncate(24 * time.Hour), Service: "atlhyper-controller", Namespace: "atlhyper", Agent: apm.GenAIAgentInvestigate, Calls: 1, Tokens: 3300}},
		command.TraceGenAICall:    spans,
		command.TraceGenAIContent: spans,
	}
}

// ownRecords 审计与时间线里的那几样
type ownRecords struct{}

func (ownRecords) MCPToolCalls(context.Context, model.GenAIOwnQuery) ([]model.GenAIMCPCall, error) {
	return []model.GenAIMCPCall{{Tool: "list", DurationMs: 30, Count: 2, ResultChars: 1000, Sized: 2}}, nil
}
func (ownRecords) ReusedConclusions(context.Context, model.GenAIOwnQuery) (model.GenAIReusedConclusions, error) {
	return model.GenAIReusedConclusions{Count: 1, Tokens: 66000}, nil
}

func serveGenAI(ops *genaiOps, path string) *httptest.ResponseRecorder {
	h := NewObserveHandler(ops, nil)
	h.SetOwnAITools(genai.OwnTools{Self: model.ServiceIdentity{Name: "atlhyper-controller", Namespace: "atlhyper"},
		Tools: []model.GenAIOwnTool{{Name: "look"}, {Name: "list", MCP: true}, {Name: "never_used"}}, Records: ownRecords{}})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/genai/uses", h.GenAIUses)
	mux.HandleFunc("GET /api/v2/genai/calls", h.GenAICalls)
	mux.HandleFunc("GET /api/v2/genai/calls/{traceId}/{spanId}", h.GenAICall)
	mux.HandleFunc("GET /api/v2/genai/calls/{traceId}/{spanId}/content", h.GenAIContent)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestGenAI_Responses(t *testing.T) {
	ops := &genaiOps{out: genaiFixture()}
	cases := []struct{ path, spec string }{
		{"/api/v2/genai/uses?cluster_id=c1&from=2026-12-01T00:00:00Z&to=2026-12-01T06:00:00Z", "/api/v2/genai/uses"},
		{"/api/v2/genai/calls?cluster_id=c1&use=" + apm.GenAIAgentInvestigate, "/api/v2/genai/calls"},
		{"/api/v2/genai/calls/t1/a?cluster_id=c1&service=atlhyper-controller", "/api/v2/genai/calls/{traceId}/{spanId}"},
		{"/api/v2/genai/calls/t1/a/content?cluster_id=c1&service=atlhyper-controller", "/api/v2/genai/calls/{traceId}/{spanId}/content"},
	}
	for _, c := range cases {
		rec := serveGenAI(ops, c.path)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s：%d %s", c.path, rec.Code, rec.Body)
		}
		// 用量页的结论在有调用时只有一句；没有调用时的补充句与按钮在 genai 包里测
		contract.AssertResponse(t, http.MethodGet, c.spec, http.StatusOK, rec.Body.Bytes(), "insight.detail[].code", "insight.detail[].params",
			"insight.actions[].code", "insight.actions[].target", "insight.actions[].target.kind", "insight.actions[].target.ref", "insight.actions[].target.name", "tools.unused[].errors[].code", "tools.unused[].errors[].count", "tools.unused[].errors[].returned",
			"tools.unused[].uses[].calls", "tools.unused[].uses[].use", "tools.unused[].uses[].use.agent", "tools.unused[].uses[].use.entry", "tools.unused[].uses[].use.environment",
			"tools.unused[].uses[].use.key", "tools.unused[].uses[].use.namespace", "tools.unused[].uses[].use.service")
	}
}

func TestGenAI_Errors(t *testing.T) {
	ops := &genaiOps{out: genaiFixture()}
	for path, want := range map[string]int{
		"/api/v2/genai/uses":                                      http.StatusBadRequest, // 缺 cluster_id
		"/api/v2/genai/uses?cluster_id=c1&from=bad":               http.StatusBadRequest,
		"/api/v2/genai/calls?cluster_id=c1&limit=0":               http.StatusBadRequest,
		"/api/v2/genai/calls/t1/a?cluster_id=c1":                  http.StatusBadRequest, // 缺 service
		"/api/v2/genai/calls/t1/a/content?cluster_id=c1&service=": http.StatusBadRequest,
	} {
		rec := serveGenAI(ops, path)
		if rec.Code != want {
			t.Errorf("%s：%d，期望 %d", path, rec.Code, want)
		}
		contract.AssertResponse(t, http.MethodGet, "/api/v2/genai/uses", http.StatusBadRequest, rec.Body.Bytes())
	}

	notFound := &genaiOps{out: map[string]any{command.TraceGenAICall: apm.GenAICallSpans{}, command.TraceGenAICalls: apm.GenAICallList{}}}
	rec := serveGenAI(notFound, "/api/v2/genai/calls/t1/a?cluster_id=c1&service=x")
	if rec.Code != http.StatusNotFound {
		t.Errorf("没问过模型：%d", rec.Code)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/genai/calls/{traceId}/{spanId}", http.StatusNotFound, rec.Body.Bytes())

	offline := &genaiOps{err: model.ErrClusterOffline}
	rec = serveGenAI(offline, "/api/v2/genai/uses?cluster_id=c1")
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("集群不在线：%d", rec.Code)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/genai/uses", http.StatusServiceUnavailable, rec.Body.Bytes())
}

// 最近的调用认 namespace 与 model（与汇总同一套条件）
func TestGenAI_CallsFilterByNamespaceAndModel(t *testing.T) {
	ops := &genaiOps{out: genaiFixture()}
	count := func(path string) int {
		rec := serveGenAI(ops, path)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s：%d %s", path, rec.Code, rec.Body)
		}
		var body model.GenAICallList
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return len(body.Items)
	}
	if n := count("/api/v2/genai/calls?cluster_id=c1&namespace=atlhyper&model=m"); n != 2 {
		t.Errorf("对得上的命名空间与模型：%d", n)
	}
	if n := count("/api/v2/genai/calls?cluster_id=c1&model=no-such-model"); n != 0 {
		t.Errorf("没用这个模型：%d", n)
	}
	if n := count("/api/v2/genai/calls?cluster_id=c1&namespace=other"); n != 0 {
		t.Errorf("别的命名空间：%d", n)
	}
}
