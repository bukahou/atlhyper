package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/investigate/llm/anthropic"
	"AtlHyper/atlhyper_master/investigate/llm/bedrock"
	"AtlHyper/atlhyper_master/investigate/llm/gemini"
	"AtlHyper/atlhyper_master/investigate/llm/llmtest"
	"AtlHyper/atlhyper_master/investigate/llm/ollama"
	"AtlHyper/atlhyper_master/investigate/llm/openai"
)

const toolLoopWireGolden = "testdata/tool_loop_wire.golden"

// wireClients 五家真的适配层，都指向同一个假上游（密钥是占位）
func wireClients(t *testing.T, up *httptest.Server) map[string]llm.LLMClient {
	t.Helper()
	const key = "test-key-placeholder"
	out := map[string]llm.LLMClient{}
	add := func(name string, c llm.LLMClient, err error) {
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		t.Cleanup(func() { _ = c.Close() })
		out[name] = c
	}
	c1, err := anthropic.NewAnthropicClient(llm.Config{APIKey: key, Model: "claude-placeholder", BaseURL: up.URL})
	add("anthropic", c1, err)
	c2, err := openai.NewOpenAIClient(key, "openai-placeholder", up.URL)
	add("openai", c2, err)
	c3, err := gemini.NewGeminiClient(key, "gemini-placeholder", up.URL)
	add("gemini", c3, err)
	c4, err := ollama.NewClient(up.URL, "ollama-placeholder")
	add("ollama", c4, err)
	return out
}

func bedrockWireClient(t *testing.T, up *httptest.Server) llm.LLMClient {
	t.Helper()
	c, err := bedrock.NewBedrockClient(llm.Config{APIKey: "test-key-placeholder", Model: "bedrock-placeholder", Region: "us-east-1"}, func(o *bedrockruntime.Options) {
		o.BaseEndpoint = aws.String(up.URL)
		o.HTTPClient = llmtest.LocalClient(up)
		o.RetryMaxAttempts = 1
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// sentBody 用真的适配层发一次，返回假上游收到的请求体（假上游一律回 400：只看发出去的，不看回答）
func sentBody(t *testing.T, client llm.LLMClient, bodies *[]string, req *llm.Request) string {
	t.Helper()
	*bodies = nil
	stream, err := client.ChatStream(context.Background(), req)
	if err == nil {
		for range stream {
		}
	}
	if len(*bodies) != 1 {
		t.Fatalf("假上游收到 %d 次请求", len(*bodies))
	}
	return (*bodies)[0]
}

// 五家适配层把同一批请求换成各自线上格式之后的请求体，与录下的基准逐字节相同
func TestToolLoop_WireBodiesSameAsRecorded(t *testing.T) {
	var bodies []string
	record := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, strings.TrimSpace(string(b)))
		http.Error(w, `{}`, http.StatusBadRequest)
	})
	plain, secure := httptest.NewServer(record), httptest.NewTLSServer(record)
	defer plain.Close()
	defer secure.Close()
	clients := wireClients(t, plain)
	clients["bedrock"] = bedrockWireClient(t, secure)

	wanted := map[string]bool{"对话：一轮里各种结果，第二轮给结论": true, "对话：一轮要调 7 个工具": true, "对话：工具执行到一半用户停止，接着再问": true,
		"对话：带工具调用的那一行没存进库，接着再问": true, "调查：取证与交报告同一轮、部分被退回、报告被退回一次": true, "调查：没有交报告的工具，轮次用完": true}
	var b strings.Builder
	for _, c := range append(chatCases(), analyzeCases()...) {
		if !wanted[c.name] {
			continue
		}
		r := &loopRig{script: c.script, window: c.window}
		synctest.Test(t, func(t *testing.T) {
			if c.setup != nil {
				c.setup(r)
			}
			c.run(t, r)
		})
		last := r.requests[len(r.requests)-1]
		fmt.Fprintf(&b, "===== %s（最后一次请求）\n", c.name)
		for _, name := range []string{"anthropic", "openai", "gemini", "ollama", "bedrock"} {
			body := maskNumbers(sentBody(t, clients[name], &bodies, last))
			if name == "gemini" {
				body = compactJSON(t, body)
			}
			fmt.Fprintf(&b, "%s\n  %s\n", name, withDigest(body))
		}
		b.WriteString("\n")
	}
	got := b.String()
	if *updateToolLoop {
		if err := os.WriteFile(toolLoopWireGolden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(toolLoopWireGolden)
	if err != nil {
		t.Fatal(err)
	}
	reportGoldenDiff(t, string(raw), got)
}

// compactJSON 去掉键值之间的空白：Gemini 的 SDK 用 protojson 编码，它有意让空白随每次构建变
func compactJSON(t *testing.T, body string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(body)); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// withDigest 请求体原样，后面附全文的摘要；系统提示词很长，换成摘要方便看
func withDigest(body string) string {
	full := digest(body)
	return shortenPrompt(body) + "（全文 " + full + "）"
}

// shortenPrompt 对话的系统提示词换成占位（全文的摘要另附，逐字节的比较不受影响）
func shortenPrompt(body string) string {
	prompt := prompts.BuildChatPrompt(MaxToolCallsPerRound)
	for _, escape := range []bool{true, false} {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(escape)
		if err := enc.Encode(prompt); err != nil {
			return body
		}
		body = strings.ReplaceAll(body, strings.TrimSpace(buf.String()), `"<系统提示词>"`)
	}
	return body
}
