package ai

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
)

// partsLoopParams 取证、先交的一部分（submit_part）与交报告
func partsLoopParams(maxRounds int) loopParams {
	finish := llm.ToolDefinition{Name: "submit_report"}
	return loopParams{SystemPrompt: "sys", UserPrompt: "u", MaxRounds: maxRounds, Finish: &finish, Parts: map[string]bool{"submit_part": true},
		Tools: []llm.ToolDefinition{{Name: "get_events"}, {Name: "submit_part"}, finish}, MaxToolResult: 1000}
}

// partExec 先交的部分按参数里的 ok 收下或退回（看结构，不看文字）；别的照收
func partExec(executed *[]string) toolExecFunc {
	return func(_ context.Context, tc *llm.ToolCall) (toolOutput, error) {
		*executed = append(*executed, tc.ID)
		if tc.Name == "submit_part" {
			var p struct {
				OK bool `json:"ok"`
			}
			_ = json.Unmarshal([]byte(tc.Params), &p)
			if !p.OK {
				return toolOutput{}, &toolkit.ParamIssuesError{Issues: []toolkit.ParamIssue{{Field: "items[0]", Category: toolkit.IssueSchema, Section: "items", Detail: "要是 object"}}}
			}
		}
		return finishOutput("收到"), nil
	}
}

func toolResultOf(requests []*llm.Request, callID string) *llm.ToolResult {
	for _, req := range requests {
		for _, m := range req.Messages {
			if m.ToolResult != nil && m.ToolResult.CallID == callID {
				return m.ToolResult
			}
		}
	}
	return nil
}

// 同一轮先交部分、再交报告：部分收下了不挡报告（一轮收尾）；部分被退回时这份报告不收，模型看过退回的原因、下一轮再交
func TestRunToolLoop_PartThenReportInSameRound(t *testing.T) {
	accepted := &scriptedLLM{rounds: [][]*llm.Chunk{{callWith("p1", "submit_part", `{"ok":true}`), call("r1", "submit_report"), done(1, 1)}}}
	var executed []string
	out, err := runToolLoop(context.Background(), accepted, partExec(&executed), partsLoopParams(8))
	if err != nil {
		t.Fatal(err)
	}
	if !out.Finished || out.Rounds != 1 || strings.Join(executed, ",") != "p1,r1" {
		t.Errorf("部分收下了：finished=%v rounds=%d executed=%v", out.Finished, out.Rounds, executed)
	}

	rejected := &scriptedLLM{rounds: [][]*llm.Chunk{
		{callWith("p1", "submit_part", `{"ok":false}`), call("r1", "submit_report"), done(1, 1)},
		{callWith("p2", "submit_part", `{"ok":true}`), call("r2", "submit_report"), done(1, 1)},
	}}
	executed = nil
	out, err = runToolLoop(context.Background(), rejected, partExec(&executed), partsLoopParams(8))
	if err != nil {
		t.Fatal(err)
	}
	if !out.Finished || out.Rounds != 2 || strings.Join(executed, ",") != "p1,p2,r2" {
		t.Errorf("部分被退回：finished=%v rounds=%d executed=%v", out.Finished, out.Rounds, executed)
	}
	if out.ReportRejections != 0 {
		t.Errorf("没收下的那次交报告不算退回：%d", out.ReportRejections)
	}
	held := toolResultOf(rejected.requests, "r1")
	if held == nil || !held.IsError || !strings.Contains(held.Content, "先交的部分被退回了") {
		t.Errorf("那次交报告的回执：%+v", held)
	}
	var tools []string
	for _, c := range out.Steps[0].ToolCalls {
		tools = append(tools, c.Tool)
	}
	if strings.Join(tools, ",") != "submit_part" || len(out.Steps[0].ToolCalls[0].Issues) != 1 {
		t.Errorf("第 1 轮的步骤只有被退回的那一部分（带退回的各处）：%+v", out.Steps[0].ToolCalls)
	}
}

// 部分不算取证：与取证同一轮时照旧按取证挡（取证的结果模型还没看到）
func TestRunToolLoop_PartDoesNotHideFreshEvidence(t *testing.T) {
	llmc := &scriptedLLM{rounds: [][]*llm.Chunk{
		{call("e1", "get_events"), callWith("p1", "submit_part", `{"ok":true}`), call("r1", "submit_report"), done(1, 1)},
		{call("r2", "submit_report"), done(1, 1)},
	}}
	var executed []string
	out, err := runToolLoop(context.Background(), llmc, partExec(&executed), partsLoopParams(8))
	if err != nil {
		t.Fatal(err)
	}
	if !out.Finished || out.Rounds != 2 || strings.Join(executed, ",") != "e1,p1,r2" {
		t.Errorf("finished=%v rounds=%d executed=%v", out.Finished, out.Rounds, executed)
	}
}

// 交报告之后再交部分：报告收下即收尾，后面的不执行（按调查结束的规则）；收尾的几轮里部分也不执行
func TestRunToolLoop_PartAfterReportOrInClosingNotRun(t *testing.T) {
	after := &scriptedLLM{rounds: [][]*llm.Chunk{{call("r1", "submit_report"), callWith("p1", "submit_part", `{"ok":true}`), done(1, 1)}}}
	var executed []string
	out, err := runToolLoop(context.Background(), after, partExec(&executed), partsLoopParams(8))
	if err != nil {
		t.Fatal(err)
	}
	if !out.Finished || strings.Join(executed, ",") != "r1" || out.RequestedCalls != 2 {
		t.Errorf("交报告之后的部分：executed=%v requested=%d", executed, out.RequestedCalls)
	}

	// 只有一轮：这一轮就是收尾
	closing := &scriptedLLM{rounds: [][]*llm.Chunk{{callWith("p1", "submit_part", `{"ok":true}`), call("r1", "submit_report"), done(1, 1)}}}
	executed = nil
	out, err = runToolLoop(context.Background(), closing, partExec(&executed), partsLoopParams(1))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(executed, ",") != "r1" || !out.Finished {
		t.Errorf("收尾的几轮只执行交报告：executed=%v", executed)
	}
	if c := out.Steps[0].ToolCalls[0]; c.Tool != "submit_part" || !strings.Contains(c.ResultSummary, "不再执行") {
		t.Errorf("收尾轮里的部分要回不再执行：%+v", c)
	}
	if got := closing.requests[0].ToolChoice; got.Name != "submit_report" {
		t.Errorf("收尾轮要求只调交报告：%+v", got)
	}
}

type partParams struct {
	Items []string `json:"items"`
}

// 深度分析的请求：先交的部分与交报告都在清单上，系统提示词按含部分的清单渲染；只有交报告开 strict；部分不经底座、按 Allow 直接调
func TestAnalyze_ReportPartsOfferedNotStrict(t *testing.T) {
	var gotPart []string
	part := toolkit.MustDefine(toolkit.Spec[partParams]{Name: "submit_part", Description: "先交的部分", Permission: toolkit.PermNone, Sensitivity: toolkit.S0Shape,
		Handler: func(_ context.Context, _ string, p partParams) (string, error) {
			gotPart = p.Items
			return "部分已收下", nil
		}})
	finished := false
	finish := toolkit.MustDefine(toolkit.Spec[partParams]{Name: "submit_report", Description: "交报告", Permission: toolkit.PermNone, Sensitivity: toolkit.S0Shape,
		Handler: func(context.Context, string, partParams) (string, error) {
			finished = true
			return "报告已收到", nil
		}})
	model := &scriptedLLM{rounds: [][]*llm.Chunk{{callWith("p1", "submit_part", `{"items":["a"]}`), callWith("r1", "submit_report", `{"items":[]}`), done(1, 1)}}}
	s := &aiServiceImpl{providerRepo: &allRolesProviderRepo{}, tools: toolkit.NewRegistry(), base: testBase(t, toolkit.NewRegistry()),
		newClient: func(llm.Config) (llm.LLMClient, error) { return model, nil }}
	var offeredPart, offeredFinish bool
	res, err := s.Analyze(context.Background(), &AnalyzeRequest{ClusterID: "c1", Channel: toolbase.ChannelAnalysis, Allow: allowEverything,
		Actor: toolbase.SystemActor(2), Via: toolbase.ViaIncident("inc-1"), UserPrompt: "证据", MaxRounds: 4,
		SystemPromptFor: func(offered func(string) bool) string {
			offeredPart, offeredFinish = offered("submit_part"), offered("submit_report")
			return "系统"
		},
		Finish: finish, ReportParts: []*toolkit.Tool{part}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Finished || !finished || !slices.Equal(gotPart, []string{"a"}) {
		t.Errorf("finished=%v part=%v", res.Finished, gotPart)
	}
	if !offeredPart {
		t.Error("系统提示词渲染时部分要在清单上（提示词按清单点名它）")
	}
	_ = offeredFinish // 交报告由提示词直接点名（常量），不经清单
	strict := map[string]bool{}
	for _, d := range model.requests[0].Tools {
		strict[d.Name] = d.Strict
	}
	if s, ok := strict["submit_part"]; !ok || s {
		t.Errorf("部分要在清单上且不开 strict：%v", strict)
	}
	if !strict["submit_report"] {
		t.Errorf("交报告开 strict：%v", strict)
	}
	for name, on := range strict {
		if on && name != "submit_report" {
			t.Errorf("只有交报告开 strict，%s 也开了", name)
		}
	}

	// 没有调用者权限：部分与交报告一样拒绝（不经底座也照查）
	if _, err := part.Call(context.Background(), "c1", nil, []byte(`{"items":[]}`)); !errors.Is(err, toolkit.ErrPermissionDenied) {
		t.Errorf("没有权限时：%v", err)
	}
}
