package ai

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/llm"
	"AtlHyper/atlhyper_master_v2/ai/prompts"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/ai/untrusted"
	"AtlHyper/atlhyper_master_v2/ai/untrusted/untrustedtest"
)

// outsideTextTools 三个查东西的工具，结果里都带着 sample：JSON 的一个字段、一段文字、失败的说明
func outsideTextTools(sample string) *toolkit.Registry {
	reg := toolkit.NewRegistry()
	add := func(name string, handler func() (string, error)) {
		reg.Register(toolkit.MustDefine(toolkit.Spec[struct{}]{Name: name, Description: "测试", Permission: toolkit.PermClusterRead, Sensitivity: toolkit.S0Shape,
			Handler: func(context.Context, string, struct{}) (string, error) { return handler() }}))
	}
	add("read_logs", func() (string, error) {
		b, err := json.Marshal([]map[string]string{{"service": "checkout", "body": sample}, {"service": "cart", "body": "ok"}})
		return string(b), err
	})
	add("read_commit", func() (string, error) { return "commit 1a2b3c4\n" + sample, nil })
	add("read_missing", func() (string, error) { return "", errors.New("查询失败: " + sample) })
	return reg
}

func toolResults(messages []llm.Message) map[string]string {
	out := map[string]string{}
	for _, m := range messages {
		if m.ToolResult != nil {
			out[m.ToolResult.CallID] = m.ToolResult.Content
		}
	}
	return out
}

// 对话：查来的文字都在界线里（成功与失败的结果都算），系统提示词逐字不变；流给页面的不带界线、也没有看不见的字符；
// 续聊回放时与第一次发的逐字相同
func TestChat_OutsideTextStaysInsideBoundary(t *testing.T) {
	for _, sample := range untrustedtest.Samples() {
		t.Run(sample.Name, func(t *testing.T) {
			model := &scriptedLLM{rounds: [][]*llm.Chunk{
				{callWith("logs", "read_logs", `{}`), callWith("commit", "read_commit", `{}`), callWith("failed", "read_missing", `{}`), done(1, 1)},
				{{Type: llm.ChunkText, Content: "看完了"}, done(1, 1)},
			}}
			reg, msgs := outsideTextTools(sample.Text), &memMsgRepo{}
			s := &aiServiceImpl{providerRepo: &usageProviderRepo{}, msgRepo: msgs, convRepo: memConvRepo{}, tools: reg, base: testBase(t, reg),
				newClient: func(llm.Config) (llm.LLMClient, error) { return model, nil }}
			chunks := runChatWith(t, s, testCaller(), []llm.Message{{Role: "user", Content: "checkout 怎么了"}})
			if len(model.requests) != 2 {
				t.Fatalf("问了模型 %d 次", len(model.requests))
			}
			for i, req := range model.requests {
				if req.SystemPrompt != prompts.BuildChatPrompt(MaxToolCallsPerRound) {
					t.Errorf("第 %d 次的系统提示词变了", i+1)
				}
			}

			sent := toolResults(model.requests[1].Messages)
			if len(sent) != 3 {
				t.Fatalf("模型收到 %d 条结果", len(sent))
			}
			for id, content := range sent {
				if !strings.Contains(content, untrustedtest.Mark) {
					t.Fatalf("%s：样例没有交到模型：%q", id, content)
				}
				if left := untrustedtest.Outside(content); strings.Contains(left, untrustedtest.Mark) {
					t.Errorf("%s：界线外面有外来的文字：%q", id, left)
				}
				if raw := untrustedtest.Raw(content); raw != "" {
					t.Errorf("%s：还有看不见的字符：%q", id, raw)
				}
			}
			for _, c := range chunks {
				if c.Type == "tool_result" && (strings.Contains(c.Content, "<"+untrusted.Tag) || untrustedtest.Raw(c.Content) != "") {
					t.Errorf("给页面的结果不带界线、不带看不见的字符：%q", c.Content)
				}
			}

			replayed := toolResults(s.replayMessages(context.Background(), msgs.saved, allowEverything, time.Now()))
			hint := roundBudgetHint(maxToolRounds - 1) // 只跟在第一次发的最后一条后面，不落库
			for id, content := range replayed {
				if content != strings.TrimSuffix(sent[id], hint) {
					t.Errorf("%s：回放与第一次发的不同：\n%q\n%q", id, sent[id], content)
				}
			}
		})
	}
}

// 调查：查来的在界线里；交报告被退回的原因、没有执行的说明是我们写的，在界线外面（模型要照着改）
func TestInvestigation_OnlyQueriedResultsInsideBoundary(t *testing.T) {
	sample := untrustedtest.Samples()[0]
	reg := outsideTextTools(sample.Text)
	s := &aiServiceImpl{tools: reg, base: testBase(t, reg)}
	caller := testCaller()
	model := &scriptedLLM{rounds: [][]*llm.Chunk{
		{callWith("logs", "read_logs", `{}`), callWith("early", "submit_report", `{}`), done(1, 1)},
		{callWith("rejected", "submit_report", `{}`), done(1, 1)},
		{callWith("late", "read_logs", `{}`), done(1, 1)},
		{callWith("final", "submit_report", `{}`), done(1, 1)},
	}}
	finish := llm.ToolDefinition{Name: "submit_report"}
	submitted := 0
	viaBase := s.toolExecutor(caller, "c1")
	exec := func(ctx context.Context, tc *llm.ToolCall) (toolOutput, error) {
		if tc.Name != finish.Name {
			return viaBase(ctx, tc)
		}
		if submitted++; submitted == 1 {
			return finishOutput(""), &toolkit.ParamIssuesError{Issues: []toolkit.ParamIssue{{Field: "summary", Detail: "不能为空"}}}
		}
		return finishOutput("报告已收到"), nil
	}
	if _, err := runToolLoop(context.Background(), model, exec, loopParams{SystemPrompt: "系统提示词", UserPrompt: "事件", MaxRounds: 4,
		Tools: append(s.toolDefinitions(caller), finish), MaxToolResult: 32000, Finish: &finish}); err != nil {
		t.Fatal(err)
	}
	got := toolResults(model.requests[len(model.requests)-1].Messages)
	if left := untrustedtest.Outside(got["logs"]); left != "" {
		t.Errorf("查来的结果整条在界线里：%q", left)
	}
	for _, id := range []string{"early", "rejected", "late"} {
		if got[id] == "" || strings.Contains(got[id], untrusted.Tag) {
			t.Errorf("%s 是我们写的说明，不进界线：%q", id, got[id])
		}
	}
}

// 用户选中的告警交给 AI：告警的文字在界线里、一个字段一行，前后的话是我们写的
func TestAlertAnalysis_AlertTextInsideBoundary(t *testing.T) {
	for _, sample := range untrustedtest.Samples() {
		got := prompts.BuildAlertAnalysisMessage([]prompts.Alert{{Kind: "Pod", Namespace: "shop", Name: "web-1", Reason: "BackOff", Message: sample.Text}}, "zh")
		if left := untrustedtest.Outside(got); strings.Contains(left, untrustedtest.Mark) || !strings.Contains(left, "请查询相关资源") || untrustedtest.Raw(got) != "" {
			t.Errorf("%s：%q", sample.Name, got)
		}
		if lines := strings.Split(got, "\n"); !slices.ContainsFunc(lines, func(l string) bool {
			return strings.HasPrefix(l, "- 告警消息: ") && strings.Contains(l, untrustedtest.Mark)
		}) {
			t.Errorf("%s：消息应当只占一行：%q", sample.Name, got)
		}
	}
}
