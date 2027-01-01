// atlhyper_master_v2/ai/complete.go
// 不查东西的一次调用（事件摘要等）：看着给好的材料写一段文字，或用交结果的工具按结构交上来
package ai

import (
	"context"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/model_v3/apm"
)

// CompleteRequest 看着给好的材料写一份结果，不给查东西的工具
type CompleteRequest struct {
	Role         string // 角色名（用于角色路由、预算扣减，如 "background"）
	SystemPrompt string
	UserPrompt   string
	// IncidentID 为哪个事件（只用于日志）；没有为空
	IncidentID string
	// Finish 交结果的工具（只给这一次用，不进注册表）：每一轮都只能调它，参数通过校验即收尾，结果由它的处理函数收下；
	// 被退回的按退回的原因改了再交，最多问 completeFinishRounds 次。没交上的以错误返回（ErrNoReport / ErrReportRejected 等，与深度分析同一套）。
	// nil = 问一次，要一段文字
	Finish *toolkit.Tool
}

// CompleteResult 结果；有 Finish 时结果在它的处理函数里，Response 是模型另写的文字（多半为空）
type CompleteResult struct {
	Response     string
	InputTokens  int
	OutputTokens int
	ProviderID   int64         // Provider ID（供调用方记录）
	ProviderName string        // Provider 名称（供调用方日志）
	Model        string        // 模型名称
	Duration     time.Duration // LLM 调用耗时
}

// completeFinishRounds 有交结果的工具时最多问几次：第一次交的被退回、或只写了文字没交的，还能再来两次
const completeFinishRounds = 3

// Complete 见 AIService
func (s *aiServiceImpl) Complete(ctx context.Context, req *CompleteRequest) (*CompleteResult, error) {
	start := time.Now()
	role := req.Role
	if role == "" {
		role = RoleBackground
	}

	roleCfg, err := s.loadAIConfigForRole(ctx, role)
	if err != nil {
		return nil, fmt.Errorf("AI 配置错误: %w", err)
	}

	llmClient, err := s.createClient(roleCfg.Config)
	if err != nil {
		s.recordProviderError(ctx, roleCfg.ProviderID, CodeConfig, err)
		return nil, fmt.Errorf("创建 LLM 客户端失败: %w", err)
	}
	defer llmClient.Close()

	ctx, agent := startAgentSpan(ctx, apm.GenAIAgentBackground, roleCfg.Config, 0, "")
	// 用户消息里有事件证据的原文：交给模型之前过兜底
	material := toolbase.ScrubMaterial(ctx, toolbase.ChannelBackground, req.UserPrompt)
	var (
		text  string
		asked int
		usage llm.Usage
		unmet error // 模型正常答完了、却没交上结果：不是提供商的问题
	)
	if req.Finish == nil {
		meter := &modelMeter{client: llmClient}
		var res llm.StreamResult
		// 流出错或没按约定收尾 → 报错，不把半截文本当结果
		res, err = meter.ask(ctx, &llm.Request{SystemPrompt: req.SystemPrompt, Thinking: thinkingFor(role), Messages: []llm.Message{{Role: "user", Content: material}}}, nil)
		asked, usage = meter.asked, meter.usage
		if err == nil {
			text = res.Text
		}
	} else {
		var out *loopOutcome
		out, err = completeWithFinish(ctx, llmClient, role, roleCfg.ContextWindow, req, material)
		text, asked, usage = out.Response, out.Rounds, out.Usage
		if err == nil {
			unmet = (&AnalyzeResult{End: out.End, InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens,
				ReportRejections: out.ReportRejections, LastReportIssues: out.LastReportIssues}).EndError()
		}
	}
	s.charge(ctx, role, roleCfg.ProviderID, asked, usage) // 失败与被打断的也记
	agent.end(err)
	if err != nil {
		if !errors.Is(ctx.Err(), context.Canceled) { // 被取消（如停机）不是提供商的问题；超时算它没答上来
			s.recordProviderError(ctx, roleCfg.ProviderID, ErrorCode(err), err)
		}
		return nil, err
	}

	// 成功调用，清除之前的错误状态
	s.clearProviderError(ctx, roleCfg.ProviderID)
	if unmet != nil {
		return nil, unmet
	}

	return &CompleteResult{
		Response:     text,
		InputTokens:  usage.InputTokens,
		OutputTokens: usage.OutputTokens,
		ProviderID:   roleCfg.ProviderID,
		ProviderName: roleCfg.ProviderName,
		Model:        roleCfg.Config.Model,
		Duration:     time.Since(start),
	}, nil
}

// completeWithFinish 只给交结果的那一个工具，与深度分析的收尾同一套：能强制的型号强制调它，不能的按提示词要求；参数按 strict 发
func completeWithFinish(ctx context.Context, client llm.LLMClient, role string, window int, req *CompleteRequest, material string) (*loopOutcome, error) {
	def := req.Finish.Definition()
	def.Strict = true
	exec := func(ctx context.Context, tc *llm.ToolCall) (toolOutput, error) {
		out, err := runTracedTool(ctx, tc, func(ctx context.Context, tc *llm.ToolCall) (string, error) {
			if tc.Name != req.Finish.Name() {
				return "", fmt.Errorf("%w：%s", toolkit.ErrUnknownTool, tc.Name)
			}
			return req.Finish.Call(ctx, "", func(string) bool { return false }, []byte(tc.Params)) // 方向是模型 → 服务端，不读数据，不要权限
		})
		if err != nil {
			logFinishRejected(req.IncidentID, tc.Name, err)
		}
		return finishOutput(out), err
	}
	return runToolLoop(ctx, client, exec, loopParams{
		SystemPrompt: req.SystemPrompt, UserPrompt: material, MaxRounds: completeFinishRounds, Tools: []llm.ToolDefinition{def},
		MaxToolResult: toolResultMaxLen(window), Finish: &def, FinishOnly: true, Thinking: thinkingFor(role), ContextWindow: window,
	})
}
