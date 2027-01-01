package openai_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/investigate/llm/openai"
)

// 一轮里的几个工具调用按模型给的 index 先后交出（与分片到达的先后、内部存放的方式无关）：
// 调查循环按这个先后判断「先取证再交报告」
func TestChatStream_ToolCallsInIndexOrder(t *testing.T) {
	frame := func(s string) string { return "data: " + s + "\n\n" }
	delta := func(index int, id, name, args string) string {
		return frame(fmt.Sprintf(`{"id":"c","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":%d,"id":%q,"type":"function","function":{"name":%q,"arguments":%q}}]},"finish_reason":null}]}`, index, id, name, args))
	}
	body := delta(1, "call_b", "submit_report", "{}") + delta(0, "call_a", "get_events", "{}") +
		delta(2, "call_c", "get_logs", "{}") +
		frame(`{"id":"c","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`) +
		frame(`[DONE]`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	client, err := openai.NewOpenAIClient("test-key-placeholder", "m", srv.URL+"/v1")
	if err != nil {
		t.Fatal(err)
	}
	for run := 0; run < 50; run++ {
		stream, err := client.ChatStream(context.Background(), &llm.Request{Messages: []llm.Message{{Role: "user", Content: "u"}},
			Tools: []llm.ToolDefinition{{Name: "get_events"}, {Name: "get_logs"}, {Name: "submit_report"}}})
		if err != nil {
			t.Fatal(err)
		}
		res, err := llm.ReadStream(context.Background(), stream, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.ToolCalls) != 3 || res.ToolCalls[0].ID != "call_a" || res.ToolCalls[1].ID != "call_b" || res.ToolCalls[2].ID != "call_c" {
			t.Fatalf("第 %d 次：按 index 先后应为 a、b、c，得到 %+v", run+1, res.ToolCalls)
		}
	}
}
