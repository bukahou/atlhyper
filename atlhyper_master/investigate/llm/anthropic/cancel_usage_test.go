package anthropic

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/llm"
)

// 回答到一半用户停止、流的缓冲正满着：message_start 给出的输入用量照样带回（被打断的调用也计费）
func TestChatStream_CancelKeepsInputUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "event: message_start\ndata: %s\n\n", messageStart(500, 150, 50))
		_, _ = fmt.Fprint(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
		for range 200 { // 多于流的缓冲
			_, _ = fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"字\"}}\n\n")
		}
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	client, err := NewAnthropicClient(llm.Config{APIKey: "sk-test", Model: "claude-haiku-5-5", BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		ctx, cancel := context.WithCancel(context.Background())
		stream, err := client.ChatStream(ctx, &llm.Request{Messages: []llm.Message{{Role: "user", Content: "问"}}})
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(3 * time.Second)
		for len(stream) < cap(stream) && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		cancel()
		time.Sleep(20 * time.Millisecond) // 读的一方慢一点（正把上一段写给页面）
		res, err := llm.ReadStream(ctx, stream, nil)
		if llm.Classify(err) != llm.ErrKindCanceled {
			t.Fatalf("应按取消算：%v", err)
		}
		if res.Usage == nil || res.Usage.InputTokens != 700 {
			t.Fatalf("输入用量丢了：%+v", res.Usage)
		}
	}
}
