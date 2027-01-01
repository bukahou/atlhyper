package ai

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/model_v3/apm"
)

// 包级的 tracer 在测试开始前就拿到了：全局的 tracer 在设置提供者之后会转给它（只在第一次设置时）
var spanRecorder = func() *tracetest.SpanRecorder {
	rec := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	return rec
}()

func spanAttr(s sdktrace.ReadOnlySpan, key string) string {
	for _, kv := range s.Attributes() {
		if string(kv.Key) == key {
			return kv.Value.Emit()
		}
	}
	return ""
}

// 一次提问是一段 invoke_agent，工具调用是它下面的 execute_tool；预算只用输入、输出两个数（缓存与推理不另加）
func TestChatLoop_AgentAndToolSpans(t *testing.T) {
	before := len(spanRecorder.Ended())
	reg := toolkit.NewRegistry()
	type noParams struct{}
	reg.Register(toolkit.MustDefine(toolkit.Spec[noParams]{
		Name: "look", Description: "看看", Sensitivity: toolkit.S0Shape,
		Handler: func(context.Context, string, noParams) (string, error) { return "ok", nil },
	}))
	providers := &usageProviderRepo{}
	withCache := &llm.Chunk{Type: llm.ChunkDone, Usage: &llm.Usage{InputTokens: 1000, OutputTokens: 40, CacheReadInputTokens: 900, CacheCreationInputTokens: 50, ReasoningOutputTokens: 20}}
	s := &aiServiceImpl{
		providerRepo: providers, msgRepo: &memMsgRepo{}, convRepo: memConvRepo{}, tools: reg, base: testBase(t, reg),
		newClient: func(llm.Config) (llm.LLMClient, error) {
			return &scriptedLLM{rounds: [][]*llm.Chunk{{call("c1", "look"), done(10, 5)}, {text("完成"), withCache}}}, nil
		},
	}
	out := make(chan *ChatChunk, 64)
	s.chatLoop(context.Background(), "c1", 42, testCaller(), nil, out, true)
	close(out)
	for range out {
	}

	if providers.tokens != 10+5+1000+40 {
		t.Errorf("预算只加输入与输出：%d", providers.tokens)
	}
	spans := spanRecorder.Ended()[before:]
	var agentSpan, toolSpan sdktrace.ReadOnlySpan
	for _, sp := range spans {
		switch spanAttr(sp, apm.GenAIAttrOperationName) {
		case apm.GenAIOpInvokeAgent:
			agentSpan = sp
		case apm.GenAIOpExecuteTool:
			toolSpan = sp
		}
	}
	if agentSpan == nil || toolSpan == nil {
		t.Fatalf("要有 invoke_agent 与 execute_tool：%d 段", len(spans))
	}
	if spanAttr(agentSpan, apm.GenAIAttrAgentName) != apm.GenAIAgentInvestigate || spanAttr(agentSpan, apm.GenAIAttrConversationID) != "42" {
		t.Errorf("用途与会话：%v", agentSpan.Attributes())
	}
	// 结果多大：按字符数（「AI 应用」页按工具数它）
	if got := spanAttr(toolSpan, apm.AtlHyperAttrToolResultChars); got != "2" {
		t.Errorf("结果字符数：%q", got)
	}
	if toolSpan.Parent().SpanID() != agentSpan.SpanContext().SpanID() || spanAttr(toolSpan, apm.GenAIAttrToolName) != "look" {
		t.Errorf("工具段挂在这次调用下面：%v", toolSpan.Attributes())
	}
	if agentSpan.Status().Code == codes.Error {
		t.Errorf("正常收尾不标错误：%+v", agentSpan.Status())
	}
}

func TestToolErrorType(t *testing.T) {
	cases := map[error]string{
		toolkit.ErrInvalidParams:    "invalid_params",
		toolkit.ErrNotFound:         "not_found",
		toolkit.ErrPermissionDenied: "permission_denied",
		context.DeadlineExceeded:    "timeout",
		context.Canceled:            "canceled",
		llm.ErrStreamIncomplete:     "tool_error",
	}
	for err, want := range cases {
		if got := toolErrorType(err); got != want {
			t.Errorf("%v → %s，期望 %s", err, got, want)
		}
	}
}
