package gemini_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/investigate/llm/gemini"
	"AtlHyper/atlhyper_master/investigate/llm/llmtest"
)

func TestContract(t *testing.T) {
	llmtest.RunContract(t, llmtest.Adapter{
		NewClient: func(t *testing.T, upstream llmtest.Endpoint) llm.LLMClient {
			client, err := gemini.NewGeminiClient("test-key-placeholder", "gemini-contract", upstream.BaseURL)
			if err != nil {
				t.Fatal(err)
			}
			return client
		},
		Wire:                  geminiWire{},
		Path:                  "/v1beta/models/gemini-contract:streamGenerateContent",
		ToolCallIDOnWire:      false, // functionCall.id 有的型号不给，适配层统一自己编
		ToolArgsInOnePiece:    "functionCall.args 是完整的 JSON 对象，随一个 GenerateContentResponse 一次给出，不分段",
		StopReasonIsEndMarker: "候选的 finishReason 是唯一的收尾标志（SSE 流里没有 [DONE] 之类的结尾，响应体提前结束 SDK 也当作读完），没有它按未完成",
	})
}

// geminiWire POST {model}:streamGenerateContent?alt=sse，每个事件一行 data: <GenerateContentResponse 的 JSON>，
// 枚举按名字写。最后一个的候选带 finishReason 与 usageMetadata
type geminiWire struct{}

func (geminiWire) Stream(reply llmtest.Reply) llmtest.Response {
	var frames [][]byte
	event := func(payload []byte) {
		frames = append(frames, slices.Concat([]byte("data: "), payload, []byte("\r\n\r\n")))
	}
	element := func(parts []any, finished bool) {
		candidate := map[string]any{"content": map[string]any{"role": "model", "parts": parts}, "index": 0}
		body := map[string]any{"candidates": []any{candidate}, "modelVersion": "gemini-contract"}
		if finished {
			switch reply.Stop {
			case llmtest.StopByContent:
				candidate["finishReason"] = "STOP"
			case llmtest.StopUnrecognized:
				candidate["finishReason"] = "NOT_A_KNOWN_REASON"
			}
			body["usageMetadata"] = map[string]any{
				"promptTokenCount":     reply.Usage.InputTokens,
				"candidatesTokenCount": reply.Usage.OutputTokens,
				"totalTokenCount":      reply.Usage.InputTokens + reply.Usage.OutputTokens,
			}
		}
		payload, _ := json.Marshal(body)
		event(payload)
	}

	for _, text := range reply.Texts {
		element([]any{map[string]any{"text": text}}, false)
	}
	if call := reply.ToolCall; call != nil {
		element([]any{map[string]any{"functionCall": map[string]any{
			"name": call.Name, "args": json.RawMessage(call.Args()),
		}}}, false)
	}
	if reply.Finished {
		if reply.Fault == llmtest.FaultUndecodable {
			event([]byte(`{"candidates":[`))
		}
		if reply.Fault == llmtest.FaultErrorObject {
			event([]byte(`{"error":{"code":500,"message":"contract test: interrupted","status":"INTERNAL"}}`))
		}
		element([]any{map[string]any{"text": ""}}, true)
	}
	return llmtest.Response{Header: http.Header{"Content-Type": {"text/event-stream"}}, Frames: frames}
}

func (geminiWire) Error(status int) llmtest.Response {
	statusName := "UNAUTHENTICATED"
	if status == http.StatusTooManyRequests {
		statusName = "RESOURCE_EXHAUSTED"
	}
	body, _ := json.Marshal(map[string]any{"error": map[string]any{
		"code": status, "message": "contract test: " + http.StatusText(status), "status": statusName,
	}})
	return llmtest.Response{
		Status: status,
		Header: http.Header{"Content-Type": {"application/json; charset=UTF-8"}},
		Frames: [][]byte{body},
	}
}
