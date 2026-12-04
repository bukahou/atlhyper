// atlhyper_master_v2/ai/analyze.go
// 通用多轮 Tool Calling 循环（非交互式，后台执行）
// 从 aiops/ai/analysis.go 提取的通用逻辑
package ai

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/llm"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/model_v3/apm"
)

const (
	DefaultAnalyzeMaxRounds = 8               // 默认最大调查轮次（设置 · AI「限制」卡片显示它）
	defaultAnalyzeTimeout   = 5 * time.Minute // 默认分析超时
)

// logFinishRejected 交报告被退回：记下哪几处、哪一类（⛔ 不带报告内容；模型拿到的退回说明在工具结果里）
func logFinishRejected(incidentID, tool string, err error) {
	issues := toolkit.Issues(err)
	if issues == nil {
		log.Warn("交报告失败", "incident", incidentID, "tool", tool, "kind", toolErrorType(err))
		return
	}
	categories, fields := make([]string, len(issues)), make([]string, len(issues))
	for i, is := range issues {
		categories[i], fields[i] = is.Category, is.Field
	}
	log.Warn("交报告被退回", "incident", incidentID, "tool", tool, "categories", categories, "fields", fields)
}

// Analyze 执行非交互式多轮 Tool Calling 分析
func (s *aiServiceImpl) Analyze(ctx context.Context, req *AnalyzeRequest) (*AnalyzeResult, error) {
	start := time.Now()
	// 默认值
	maxRounds := req.MaxRounds
	if maxRounds <= 0 {
		maxRounds = DefaultAnalyzeMaxRounds
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = defaultAnalyzeTimeout
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// 获取角色配置（Provider + 预算检查）
	role := req.Role
	if role == "" {
		role = RoleAnalysis
	}
	roleCfg, err := s.loadAIConfigForRole(ctx, role)
	if err != nil {
		return nil, fmt.Errorf("AI 配置错误: %w", err)
	}

	// 创建 LLM 客户端
	llmClient, err := s.createClient(roleCfg.Config)
	if err != nil {
		s.recordProviderError(ctx, roleCfg.ProviderID, CodeConfig, err)
		return nil, fmt.Errorf("创建 LLM 客户端失败: %w", err)
	}
	defer llmClient.Close()

	agentName := req.Agent
	if agentName == "" {
		agentName = apm.GenAIAgentIncidentAnalysis
	}
	ctx, agent := startAgentSpan(ctx, agentName, roleCfg.Config, 0, req.IncidentID)

	log.Info("分析开始",
		"cluster", req.ClusterID,
		"role", role,
		"provider", roleCfg.ProviderName,
		"model", roleCfg.Config.Model,
		"maxRounds", maxRounds,
	)

	tools := s.tools.Definitions(req.Allow)
	var finish *llm.ToolDefinition
	if req.Finish != nil {
		def := req.Finish.Definition()
		def.Strict = true // 交报告的参数嵌套多层：不约束时模型会把对象写成带标签的字符串，校验不过、反复重交
		finish = &def
		tools = append(tools, def)
	}
	exec := func(ctx context.Context, tc *llm.ToolCall) (string, error) {
		return runTracedTool(ctx, tc, func(ctx context.Context, tc *llm.ToolCall) (string, error) {
			if req.Finish != nil && tc.Name == req.Finish.Name() {
				out, err := req.Finish.Call(ctx, req.ClusterID, req.Allow, []byte(tc.Params))
				if err != nil {
					logFinishRejected(req.IncidentID, tc.Name, err)
				}
				return out, err
			}
			return s.tools.Execute(ctx, req.ClusterID, req.Allow, tc)
		})
	}
	out, err := runToolLoop(ctx, llmClient, exec, loopParams{
		SystemPrompt:  req.SystemPrompt,
		UserPrompt:    req.UserPrompt,
		MaxRounds:     maxRounds,
		Tools:         tools,
		MaxToolResult: toolResultMaxLen(roleCfg.ContextWindow),
		Finish:        finish,
		OnStep:        req.OnStep,
	})
	s.RecordUsage(context.WithoutCancel(ctx), role, roleCfg.ProviderID, out.InputTokens, out.OutputTokens) // 失败与中止也记
	agent.end(err)
	if err != nil {
		s.recordProviderError(ctx, roleCfg.ProviderID, ErrorCode(err), err)
		return nil, err
	}
	if out.Response != "" || out.Finished {
		s.clearProviderError(ctx, roleCfg.ProviderID)
	}

	log.Info("分析完成",
		"cluster", req.ClusterID,
		"rounds", out.Rounds,
		"tools", out.ToolCalls,
		"tokens", out.InputTokens+out.OutputTokens,
	)
	return &AnalyzeResult{
		Response:     out.Response,
		Finished:     out.Finished,
		ToolCalls:    out.ToolCalls,
		InputTokens:  out.InputTokens,
		OutputTokens: out.OutputTokens,
		ProviderName: roleCfg.ProviderName,
		Model:        roleCfg.Config.Model,
		Steps:        out.Steps,
		Duration:     time.Since(start),
	}, nil
}
