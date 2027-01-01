package ai

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/investigate/llm/openai"
)

// 真的 OpenAI 兼容客户端接调查循环：交报告那一轮的流没有正常收尾（截断、被拦、断流、没有或认不出停止原因、
// 夹着解不开的分段或错误对象）时，报告不交、工具不执行；data: 后有没有空格都认；每种情况的用量都照记
func TestRunToolLoop_OpenAIReportStreamMustEndProperly(t *testing.T) {
	frame := func(s string) string { return "data: " + s + "\n\n" }
	delta := frame(fmt.Sprintf(`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"f","function":{"name":"submit_report","arguments":%q}}]}}]}`, `{"summary":"s"}`))
	done := frame("[DONE]")
	usage := frame(`{"choices":[],"usage":{"prompt_tokens":12,"completion_tokens":9}}`)
	end := func(reason string) string {
		return frame(fmt.Sprintf(`{"choices":[{"index":0,"delta":{},"finish_reason":%q}]}`, reason))
	}
	for _, tc := range []struct {
		name, body string
		submitted  bool
		want       AnalyzeEnd
	}{
		{"正常收尾", delta + end("tool_calls") + usage + done, true, EndSubmitted},
		{"到了输出上限", delta + end("length") + usage + done, false, EndOutputTruncated},
		{"被安全审核拦下", delta + end("content_filter") + usage + done, false, EndContentFiltered},
		{"没等到结束标记就断了", delta + end("tool_calls") + usage, false, EndModelError},
		{"没有停止原因", delta + usage + done, false, EndModelError},
		{"停止原因认不出", delta + end("unknown") + usage + done, false, EndModelError},
		{"夹着解不开的分段", delta + frame(`{"choices":[`) + end("tool_calls") + usage + done, false, EndModelError},
		{"报告之后收到错误对象", delta + end("tool_calls") + frame(`{"error":{"message":"interrupted"}}`) + usage + done, false, EndModelError},
		{"截断那一行冒号后没有空格", delta + strings.Replace(end("length"), "data: ", "data:", 1) + usage + done, false, EndOutputTruncated},
		{"每一行冒号后都没有空格", strings.ReplaceAll(delta+end("tool_calls")+usage+done, "data: ", "data:"), true, EndSubmitted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			client, err := openai.NewOpenAIClient("test-key-placeholder", "gpt-placeholder", srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			finish := llm.ToolDefinition{Name: "submit_report"}
			executed := 0
			exec := func(_ context.Context, tc *llm.ToolCall) (string, error) {
				executed++
				return "已收到", nil
			}
			out, _ := runToolLoop(context.Background(), client, textExec(exec), loopParams{
				SystemPrompt: "sys", UserPrompt: "u", MaxRounds: 4, Finish: &finish,
				Tools: []llm.ToolDefinition{{Name: "get_events"}, finish}, MaxToolResult: 1000,
			})
			if out.Finished != tc.submitted || out.End != tc.want {
				t.Errorf("交上=%v 结束=%s，应为 交上=%v 结束=%s", out.Finished, out.End, tc.submitted, tc.want)
			}
			if wantExec := map[bool]int{true: 1, false: 0}[tc.submitted]; executed != wantExec {
				t.Errorf("执行了 %d 次工具，应为 %d", executed, wantExec)
			}
			if out.InputTokens+out.OutputTokens != 21 {
				t.Errorf("用量没照记：输入 %d 输出 %d", out.InputTokens, out.OutputTokens)
			}
		})
	}
}
