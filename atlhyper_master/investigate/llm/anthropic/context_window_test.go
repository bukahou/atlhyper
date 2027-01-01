package anthropic

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
)

// textStream 只有一段文字的流，收尾的停止原因是 stop
func textStream(stop string) *fakeMessagesAPI {
	return &fakeMessagesAPI{events: []string{
		messageStart(10, 0, 0),
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"半截的回"}}`,
		`{"type":"content_block_stop","index":0}`,
		messageDelta(stop, 5, ""),
		messageStop,
	}}
}

// 上下文窗口满了被截断、只有文字：按到了输出上限收尾（通用层据此按输出截断算失败），不当成正常说完；
// 对照：同样的流以 end_turn 收尾照常说完
func TestChatStream_ContextWindowExceededIsLength(t *testing.T) {
	for stop, want := range map[string]llm.FinishReason{
		"model_context_window_exceeded": llm.FinishLength,
		"end_turn":                      llm.FinishStop,
		"max_tokens":                    llm.FinishLength,
	} {
		ch, err := newTestClient(t, textStream(stop)).ChatStream(context.Background(), &llm.Request{
			Messages: []llm.Message{{Role: "user", Content: "q"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		chunks := drain(t, ch)
		last := chunks[len(chunks)-1]
		if last.Type != llm.ChunkDone || last.FinishReason != want {
			t.Errorf("%s：收尾应为 done / %q：%+v", stop, want, last)
		}
	}
}

// 上下文窗口满了、带着工具调用：仍按中断（与改之前一样不执行工具）
func TestChatStream_ContextWindowExceededWithToolUseNotCompleted(t *testing.T) {
	api := &fakeMessagesAPI{events: []string{
		messageStart(10, 0, 0),
		`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_01","name":"get_pods","input":{}}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"namespace\":\"shop\"}"}}`,
		`{"type":"content_block_stop","index":0}`,
		messageDelta("model_context_window_exceeded", 5, ""),
		messageStop,
	}}
	ch, err := newTestClient(t, api).ChatStream(context.Background(), &llm.Request{
		Messages: []llm.Message{{Role: "user", Content: "q"}},
		Tools:    []llm.ToolDefinition{{Name: "get_pods"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	chunks := drain(t, ch)
	last := chunks[len(chunks)-1]
	if last.Type == llm.ChunkDone && (last.FinishReason == llm.FinishToolCalls || last.FinishReason == llm.FinishStop) {
		t.Errorf("上下文窗口满了的工具调用不当成正常收尾：%+v", last)
	}
}
