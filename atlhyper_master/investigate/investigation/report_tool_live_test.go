//go:build liveapi

// 真实调用 Claude 的交报告工具复现（默认不编译、不进 CI）：
//
//	ANTHROPIC_API_KEY=... go test -tags liveapi ./atlhyper_master/investigate/investigation/ -run TestLiveReportToolChange -count=1 -v
//
// 发的是与线上同一份工具定义（strict）、同一个适配层；提示词只有合成的测试内容。
// LIVE_STRICT=0 时不带 strict（对照用）。每跑一次是一次计费调用
package investigation

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/investigate/llm/anthropic"
)

const liveReportPrompt = `这是一次合成的测试，不涉及真实集群。
事件：Deployment demo/web-app 的容器 web 最近 1 小时因内存超限被终止 12 次，当前 limits.memory 为 32Mi。
请直接调用 submit_report 交报告：summary 简短写；causes 的直接原因写被内存超限终止（把握 0.95）、根本原因写上限太小（把握 0.8）、gap 交空串；confirmed 写一条（依据写「最近 1 小时被终止 12 次」），ruledOut、open 交空数组。
proposals 给一条：改动类型 set_resources，对象 Deployment demo/web-app，容器名 web，limits 的 memory 改成 64Mi（requests 不改）。`

func TestLiveReportToolChange(t *testing.T) {
	key := os.Getenv("ANTHROPIC_API_KEY")
	if key == "" {
		t.Skip("没有 ANTHROPIC_API_KEY")
	}
	model := os.Getenv("LIVE_MODEL")
	if model == "" {
		model = "claude-haiku-5-5"
	}
	client, err := anthropic.NewAnthropicClient(llm.Config{APIKey: key, Model: model})
	if err != nil {
		t.Fatal(err)
	}
	def := newReportTool(&reportBox{}, "", nil, reportCode{}).Definition()
	def.Strict = os.Getenv("LIVE_STRICT") != "0"

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	ch, err := client.ChatStream(ctx, &llm.Request{
		SystemPrompt: "你是 SRE 助手。按用户的要求调用工具交报告。",
		Messages:     []llm.Message{{Role: "user", Content: liveReportPrompt}},
		Tools:        []llm.ToolDefinition{def},
		ToolChoice:   llm.RequireTool(ReportName),
	})
	if err != nil {
		t.Fatal(err)
	}
	var params string
	for c := range ch {
		switch c.Type {
		case llm.ChunkToolCall:
			params = c.ToolCall.Params
		case llm.ChunkError:
			t.Fatal(c.Error)
		case llm.ChunkDone:
			if c.Usage != nil {
				t.Logf("用量：输入 %d，输出 %d", c.Usage.InputTokens, c.Usage.OutputTokens)
			}
		}
	}
	if params == "" {
		t.Fatal("没有调用交报告的工具")
	}
	var got struct {
		Proposals []struct {
			Change json.RawMessage `json:"change"`
		} `json:"proposals"`
	}
	if err := json.Unmarshal([]byte(params), &got); err != nil {
		t.Fatalf("参数不是 JSON：%v", err)
	}
	t.Logf("strict=%v model=%s", def.Strict, model)
	t.Logf("交上来的参数：%s", params)
	for i, p := range got.Proposals {
		t.Logf("proposals[%d].change = %s", i, p.Change)
	}
	if _, err := newReportTool(&reportBox{}, "", nil, reportCode{}).Call(ctx, "", func(string) bool { return true }, []byte(params)); err != nil {
		t.Errorf("交报告被退回：%v", err)
	}
}
