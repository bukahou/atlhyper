package anthropic

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"AtlHyper/atlhyper_master/investigate/llm"
)

// 进程注册了全局的 tracer provider 时，SDK 也不另打大模型调用的段（公共层已经打了一份，再打每轮就成两段）
func TestClient_NoSDKSpans(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	t.Cleanup(func() { otel.SetTracerProvider(prev) })

	api := &fakeMessagesAPI{events: []string{
		messageStart(10, 0, 0),
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"好"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":1}}`,
		messageStop,
	}}
	client := newTestClient(t, api)
	ch, err := client.ChatStream(context.Background(), &llm.Request{Messages: []llm.Message{{Role: "user", Content: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	drain(t, ch)
	if spans := rec.Ended(); len(spans) != 0 {
		names := []string{}
		for _, s := range spans {
			names = append(names, s.Name())
		}
		t.Errorf("SDK 不应自己打段：%v", names)
	}
}
