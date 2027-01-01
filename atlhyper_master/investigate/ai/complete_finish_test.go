package ai

import (
	"context"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
)

type lookParams struct {
	Line string `json:"line" jsonschema:"一句话"`
}

// lookTool 交一句话的工具：超过 5 个字退回，收下的放进 got
func lookTool(got *string) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[lookParams]{Name: "submit_look", Description: "交", Permission: toolkit.PermNone, Sensitivity: toolkit.S0Shape,
		Handler: func(_ context.Context, _ string, p lookParams) (string, error) {
			if len([]rune(p.Line)) > 5 {
				return "", &toolkit.ParamIssuesError{Issues: []toolkit.ParamIssue{{Field: "line", Category: toolkit.IssueTooLong, Detail: "太长"}}}
			}
			*got = p.Line
			return "收到", nil
		}})
}

func submitLook(id, line string) *llm.Chunk {
	return &llm.Chunk{Type: llm.ChunkToolCall, ToolCall: &llm.ToolCall{ID: id, Name: "submit_look", Params: `{"line":"` + line + `"}`}}
}

// 不查东西、按结构交的那种用法：从第一轮起就只能调交结果的工具（strict、最低一档思考），被退回的改了再交，
// 只写文字的提醒一次；到最后也没交上的以错误返回，⛔ 不把那段文字当结果。各轮用量都记
func TestComplete_WithFinish(t *testing.T) {
	for name, c := range map[string]struct {
		rounds [][]*llm.Chunk
		want   string // 收下的
		err    error
	}{
		"一次交上":       {rounds: [][]*llm.Chunk{{submitLook("1", "内存不够"), done(10, 1)}}, want: "内存不够"},
		"退回一次改好":     {rounds: [][]*llm.Chunk{{submitLook("1", "内存不够用所以被终止"), done(10, 1)}, {submitLook("2", "内存不够"), done(10, 1)}}, want: "内存不够"},
		"先写文字，提醒后交上": {rounds: [][]*llm.Chunk{{text("内存不够"), done(10, 1)}, {submitLook("1", "内存不够"), done(10, 1)}}, want: "内存不够"},
		"一直只写文字":     {rounds: [][]*llm.Chunk{{text("内存不够"), done(10, 1)}, {text("内存不够"), done(10, 1)}}, err: ErrNoReport},
		"每次都被退回":     {rounds: [][]*llm.Chunk{{submitLook("1", "一二三四五六"), done(10, 1)}, {submitLook("2", "一二三四五六"), done(10, 1)}, {submitLook("3", "一二三四五六"), done(10, 1)}}, err: ErrReportRejected},
		"到了输出上限的不执行": {rounds: [][]*llm.Chunk{{submitLook("1", "内存不够"), {Type: llm.ChunkDone, FinishReason: llm.FinishLength}}}, err: ErrOutputTruncated},
	} {
		t.Run(name, func(t *testing.T) {
			model := &scriptedLLM{rounds: c.rounds}
			s := &aiServiceImpl{providerRepo: &allRolesProviderRepo{}, tools: toolkit.NewRegistry(), newClient: func(llm.Config) (llm.LLMClient, error) { return model, nil }}
			got := ""
			res, err := s.Complete(context.Background(), &CompleteRequest{Role: RoleBackground, SystemPrompt: "系统", UserPrompt: "证据", Finish: lookTool(&got)})
			if !errors.Is(err, c.err) || (err == nil) != (c.err == nil) || got != c.want {
				t.Fatalf("收下 %q，错误 %v；要 %q、%v", got, err, c.want, c.err)
			}
			if err == nil && (res.InputTokens != 10*len(c.rounds) || res.OutputTokens != len(c.rounds)) {
				t.Errorf("用量是各轮合计：%+v", res)
			}
			if len(model.requests) != len(c.rounds) {
				t.Fatalf("问了 %d 次，要 %d 次", len(model.requests), len(c.rounds))
			}
			for i, req := range model.requests {
				if req.SystemPrompt != "系统" || req.Thinking != llm.ThinkingMinimal || req.ToolChoice != llm.RequireTool("submit_look") || len(req.Tools) != 1 || !req.Tools[0].Strict {
					t.Errorf("第 %d 次：%+v", i+1, req)
				}
			}
			if name == "先写文字，提醒后交上" {
				if last := model.requests[1].Messages[len(model.requests[1].Messages)-1]; last.Role != "user" || !strings.Contains(last.Content, "submit_look") {
					t.Errorf("提醒用工具交：%+v", last)
				}
			}
		})
	}
}
