package ai

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/shared/scrub"
	"AtlHyper/common/truncate"
	"AtlHyper/model_v3/command"
)

// toolDefinitions 发给模型的工具清单（底座没接上时一个也不给）
func (s *aiServiceImpl) toolDefinitions(c toolbase.Caller) []llm.ToolDefinition {
	if s.base == nil {
		return nil
	}
	return s.base.Definitions(c)
}

// toolExecutor 工具循环的执行函数：经底座执行
func (s *aiServiceImpl) toolExecutor(caller toolbase.Caller, clusterID string) toolExecFunc {
	return func(ctx context.Context, tc *llm.ToolCall) (toolOutput, error) {
		res, err := s.invokeTool(ctx, caller, clusterID, tc)
		if err != nil {
			return toolOutput{}, err
		}
		return toolOutputOf(res), nil
	}
}

// invokeTool 经底座执行一次工具调用（记一段链路）；底座没接上时拒绝
func (s *aiServiceImpl) invokeTool(ctx context.Context, c toolbase.Caller, clusterID string, tc *llm.ToolCall) (*toolbase.Result, error) {
	var res *toolbase.Result
	_, err := runTracedTool(ctx, tc, func(ctx context.Context, tc *llm.ToolCall) (string, error) {
		if s.base == nil {
			return "", fmt.Errorf("%w：工具底座没有接上", toolkit.ErrUnknownTool)
		}
		r, err := s.base.Invoke(ctx, c, toolbase.Call{ClusterID: clusterID, CallID: tc.ID, Name: tc.Name, Params: tc.Params})
		if err != nil {
			return "", err
		}
		res = r
		return r.ForModel, nil
	})
	return res, err
}

// clipToolResult 工具结果按字符截断后交给模型
func clipToolResult(s string, maxLen int) string {
	return truncate.Runes(s, maxLen, "...(已截断)")
}

// toolExecFunc 执行一次工具调用
type toolExecFunc func(ctx context.Context, tc *llm.ToolCall) (toolOutput, error)

// toolOutput 一次工具调用交回循环的：给模型的话，以及存库、记进调查步骤时要的权限、档与留存策略
type toolOutput struct {
	Text string
	// Record 步骤只存这一句（读代码的仓库、提交、路径、行段）；空 = 照 Text 截
	Record string
	Access toolkit.Access
	Label  string
	Keep   toolbase.Retention
	// Withheld 没交给 AI（没有执行）：只记原因、哪一类、到资源页哪个对象去看
	Withheld *toolbase.Withheld
	// Redactions 交给 AI 之前兜底换掉的计数；Narrowed 按名单去掉了什么
	Redactions []scrub.Count
	Narrowed   command.Narrowing
	// Receipt 交报告的回执（成功与退回的原因都是我们自己写的话），不是查来的内容
	Receipt bool
	// Result 底座交回的原样（对话要它的图、引用与存库的那一份）；不经底座的（交报告）与没成功的为 nil
	Result *toolbase.Result
}

// toolOutputOf 底座的结果 → 交给循环的；步骤的摘要不带只交给同步等待方的部分（如容器日志）
func toolOutputOf(res *toolbase.Result) toolOutput {
	record := res.Record
	if record == "" {
		record = res.ToStore
	}
	return toolOutput{Text: res.ForModel, Record: record, Access: res.Access, Label: res.Label, Keep: res.Keep, Redactions: res.Redactions, Narrowed: res.Narrowed, Result: res}
}

// finishOutput 交报告的工具的结果：形状档、不要权限、照存
func finishOutput(text string) toolOutput {
	return toolOutput{Text: text, Receipt: true, Access: toolkit.Access{Sensitivity: toolkit.S0Shape}, Keep: toolbase.Retention{Store: true}}
}
