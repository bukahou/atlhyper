package ai

import (
	"flag"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/llm"
	"AtlHyper/atlhyper_master_v2/ai/prompts"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	aitools "AtlHyper/atlhyper_master_v2/ai/tools"
	"AtlHyper/atlhyper_master_v2/codehost"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/goldenfile"
)

var updateChatRequest = flag.Bool("update-chat-request", false, "按现在的代码重写 testdata/chat_request.golden")

// everyOptional 可选的依赖都给上（只为让全部工具都登记，不会真的去读）
type everyOptional struct {
	aitools.ChainReader
	aitools.SnapshotReader
	aitools.CodeSourceReader
}

// 对话里交给模型的与对照文件逐行相同：系统提示词、各级看得到的每个工具（名字、说明、参数结构）、提问后面附的那一行、选中告警时后端拼的问题。
// 走真的 Chat，工具是真的那一套（可选的也登记上），记的是模型那一头收到的
func TestChatRequest_SameAsRecorded(t *testing.T) {
	registry := toolkit.NewRegistry()
	every := everyOptional{}
	aitools.Register(registry, aitools.Deps{Chains: every, Snapshots: every, CodeSources: every, GitHub: struct{ codehost.CodeHost }{}})
	// ask 这一级的人问一次，回模型收到的
	ask := func(level int, change func(*ChatRequest)) *llm.Request {
		r := &loopRig{script: []scriptedRound{round(text("好"), usageDone(llm.FinishStop, 1, 1, 0))}}
		service := r.service(t)
		service.tools, service.base = registry, testBase(t, registry)
		req := &ChatRequest{ConversationID: 7, ClusterID: "c1", UserID: 7, Username: "alice", Level: level, Message: "checkout 为什么重启？",
			Language: "zh", TimeZone: time.FixedZone("UTC+9", 9*3600), Allow: func(p string) bool { return middleware.Allowed(level, middleware.Permission(p)) }}
		if change != nil {
			change(req)
		}
		synctest.Test(t, func(t *testing.T) {
			ch, err := service.Chat(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			for range ch {
			}
		})
		if len(r.requests) != 1 {
			t.Fatalf("问了模型 %d 次", len(r.requests))
		}
		return r.requests[0]
	}
	lastMessage := func(req *llm.Request) string { return maskNumbers(req.Messages[len(req.Messages)-1].Content) }

	full := ask(middleware.RoleAdmin, nil)
	if len(full.Tools) < 20 {
		t.Fatalf("只拿到 %d 个工具，登记的办法可能失效了", len(full.Tools))
	}
	var b strings.Builder
	section := func(title, body string) { fmt.Fprintf(&b, "=== %s ===\n%s\n", title, body) }
	section("系统提示词", goldenfile.Text(full.SystemPrompt))
	for _, language := range prompts.WritingLanguages() {
		asked := ask(middleware.RoleAdmin, func(r *ChatRequest) { r.Language = language })
		if asked.SystemPrompt != full.SystemPrompt {
			t.Errorf("系统提示词随界面语言（%s）变了", language)
		}
		section("提问，界面语言 "+language, goldenfile.Text(lastMessage(asked)))
		section("分析选中的告警，界面语言 "+language, goldenfile.Text(lastMessage(ask(middleware.RoleAdmin, func(r *ChatRequest) {
			r.Message, r.Language = "", language
			r.Alerts = []prompts.Alert{{Kind: "Pod", Namespace: "shop", Name: "checkout-7c9f-abcde", Reason: "BackOff", Message: "Back-off restarting failed container", Timestamp: "2000-01-01T00:00:00Z"}}
		}))))
	}
	section("没有设备时区时的提问", goldenfile.Text(lastMessage(ask(middleware.RoleAdmin, func(r *ChatRequest) { r.TimeZone = nil }))))
	b.WriteString(goldenfile.ToolList("3 级", recordedTools(full.Tools), nil))
	for _, level := range []int{middleware.RoleOperator, middleware.RoleViewer} {
		req := ask(level, nil)
		if req.SystemPrompt != full.SystemPrompt {
			t.Errorf("%d 级的系统提示词与 3 级的不同", level)
		}
		b.WriteString(goldenfile.ToolList(fmt.Sprintf("%d 级", level), recordedTools(req.Tools), recordedTools(full.Tools)))
	}
	goldenfile.Check(t, "testdata/chat_request.golden", b.String(), *updateChatRequest, "go test . -run TestChatRequest_SameAsRecorded -update-chat-request")
}

func recordedTools(defs []llm.ToolDefinition) []goldenfile.Tool {
	out := make([]goldenfile.Tool, len(defs))
	for i, d := range defs {
		out[i] = goldenfile.Tool{Name: d.Name, Description: d.Description, Parameters: d.Parameters}
		if d.Strict {
			out[i].Note = "（strict）"
		}
	}
	return out
}
