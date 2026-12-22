// atlhyper_master_v2/ai/analyze.go
// 通用多轮 Tool Calling 循环（非交互式，后台执行）
// 从 aiops/ai/analysis.go 提取的通用逻辑
package ai

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/llm"
	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/common/truncate"
	"AtlHyper/model_v3/apm"
)

const (
	DefaultAnalyzeMaxRounds = 8               // 默认最大调查轮次（设置 · AI「限制」卡片显示它）
	defaultAnalyzeTimeout   = 5 * time.Minute // 默认分析超时
)

// 交报告被退回时日志里每次最多记几处、说明最多几个字符
const (
	maxLoggedIssues   = 20
	maxLoggedReasonLn = 300
)

// logFinishRejected 交报告被退回：先记一行哪几处、哪一类，再逐处记字段、被退回的值、为什么不行。
// 值只有改动、数值这类短值（处理函数只给这些填 Value，已限长）；正文类字段只有字数，⛔ 不带报告原文。
// schema 没过的说明是校验库的原文，类型不对时会带上交的值（可能是正文），⛔ 不进日志（模型与调查步骤里有）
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
	log.Warn("交报告被退回", "incident", incidentID, "tool", tool, "count", len(issues), "categories", categories, "fields", fields)
	for i, is := range issues {
		if i == maxLoggedIssues {
			log.Warn("交报告被退回的其余各处不再逐条记", "incident", incidentID, "tool", tool, "more", len(issues)-maxLoggedIssues)
			break
		}
		attrs := []any{"incident", incidentID, "tool", tool, "field", is.Field, "category", is.Category}
		if is.Section != "" {
			attrs = append(attrs, "section", is.Section)
		}
		if is.Value != "" {
			attrs = append(attrs, "value", toolkit.ClipValue(is.Value))
		}
		if is.Category != toolkit.IssueSchema && is.Detail != "" {
			attrs = append(attrs, "reason", truncate.Runes(is.Detail, maxLoggedReasonLn, "…"))
		}
		log.Warn("交报告被退回的一处", attrs...)
	}
}

// offeredIn 一份工具清单的「在不在清单上」
func offeredIn(defs []llm.ToolDefinition) func(name string) bool {
	names := make(map[string]bool, len(defs))
	for _, d := range defs {
		names[d.Name] = true
	}
	return func(name string) bool { return names[name] }
}

// toolOutputOf 底座的结果 → 交给调查循环的一步；步骤的摘要不带只交给同步等待方的部分（如容器日志）
func toolOutputOf(res *toolbase.Result) toolOutput {
	record := res.Record
	if record == "" {
		record = res.ToStore
	}
	return toolOutput{Text: res.ForModel, Record: record, Access: res.Access, Label: res.Label, Keep: res.Keep, Redactions: res.Redactions, Narrowed: res.Narrowed}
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

	// 分析与复盘起草按通道定敏感上限、留存与审计：没说是哪一种就不执行（⛔ 不按某个默认通道放行）
	if req.Channel != toolbase.ChannelAnalysis && req.Channel != toolbase.ChannelPostmortem {
		return nil, fmt.Errorf("分析请求的通道不对：%q", req.Channel)
	}
	// 一次分析一份：读代码的调用上限等在各次工具调用之间共用
	run := req.Run
	if run == nil {
		run = toolkit.NewRun()
	}
	caller := toolbase.Caller{Actor: req.Actor, Channel: req.Channel, Allow: req.Allow, Via: req.Via, TimeZone: req.TimeZone, Run: run}
	if req.IncidentID != "" {
		caller.About = &toolkit.Ref{Kind: toolkit.RefIncident, Name: req.IncidentID}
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

	// 只给只读工具（通道表决定）：分析本身就是这次调查，会再调大模型、写报告的工具（analyze_incident）不给，工具名也就不会进正文
	tools := s.toolDefinitions(caller)
	parts := make(map[string]*toolkit.Tool, len(req.ReportParts))
	partNames := make(map[string]bool, len(req.ReportParts))
	for _, p := range req.ReportParts {
		parts[p.Name()], partNames[p.Name()] = p, true
		tools = append(tools, p.Definition()) // 不开 strict：厂商把 strict 的结构编成语法，语法有大小上限
	}
	systemPrompt := req.System(offeredIn(tools)) // 系统提示词点名的工具都在这一份清单上
	var finish *llm.ToolDefinition
	if req.Finish != nil {
		def := req.Finish.Definition()
		def.Strict = true // 交报告的参数嵌套多层：不约束时模型会把对象写成带标签的字符串，校验不过、反复重交
		finish = &def
		tools = append(tools, def)
	}
	exec := func(ctx context.Context, tc *llm.ToolCall) (toolOutput, error) {
		// 交报告的工具方向是模型 → 服务端、不读数据：不经底座，直接调
		if req.Finish != nil && tc.Name == req.Finish.Name() {
			out, err := runTracedTool(ctx, tc, func(ctx context.Context, tc *llm.ToolCall) (string, error) {
				return req.Finish.Call(ctx, req.ClusterID, req.Allow, []byte(tc.Params))
			})
			if err != nil {
				logFinishRejected(req.IncidentID, tc.Name, err)
			}
			return finishOutput(out), err
		}
		if part := parts[tc.Name]; part != nil {
			// 交报告之前先交的部分：方向同交报告，不经底座
			out, err := runTracedTool(ctx, tc, func(ctx context.Context, tc *llm.ToolCall) (string, error) {
				return part.Call(ctx, req.ClusterID, req.Allow, []byte(tc.Params))
			})
			if err != nil {
				logFinishRejected(req.IncidentID, tc.Name, err)
			}
			return finishOutput(out), err
		}
		res, err := s.invokeTool(ctx, caller, req.ClusterID, tc)
		if err != nil {
			return toolOutput{}, err
		}
		return toolOutputOf(res), nil
	}
	out, err := runToolLoop(ctx, llmClient, exec, loopParams{
		SystemPrompt: systemPrompt,
		// 用户消息里有事件证据的原文（链路错误信息、K8s 事件消息）：交给模型之前过兜底
		UserPrompt:    toolbase.ScrubPrompt(ctx, req.Channel, "prompt", req.UserPrompt),
		MaxRounds:     maxRounds,
		Tools:         tools,
		MaxToolResult: toolResultMaxLen(roleCfg.ContextWindow),
		Finish:        finish,
		Parts:         partNames,
		OnStep:        req.OnStep,
		ContextWindow: roleCfg.ContextWindow,
	})
	s.RecordUsage(context.WithoutCancel(ctx), role, roleCfg.ProviderID, llm.Usage{InputTokens: out.InputTokens, OutputTokens: out.OutputTokens, CacheReadInputTokens: out.CacheReadTokens}) // 失败与中止也记
	agent.end(err)
	if err != nil {
		s.recordProviderError(ctx, roleCfg.ProviderID, ErrorCode(err), err)
		return nil, err
	}
	switch out.End {
	case EndSubmitted, EndAnswered, EndNoReport, EndReportRejected:
		s.clearProviderError(ctx, roleCfg.ProviderID) // 模型正常答完了（没交上是调查的结果，不是提供商出错）
	}

	log.Info("分析完成",
		"cluster", req.ClusterID,
		"end", out.End,
		"rounds", out.Rounds,
		"tools", out.ToolCalls,
		"requested", out.RequestedCalls,
		"tokens", out.InputTokens+out.OutputTokens,
	)
	return &AnalyzeResult{
		End:            out.End,
		Response:       out.Response,
		Finished:       out.Finished,
		ToolCalls:      out.ToolCalls,
		RequestedCalls: out.RequestedCalls,
		InputTokens:    out.InputTokens,
		OutputTokens:   out.OutputTokens,
		ProviderName:   roleCfg.ProviderName,
		Model:          roleCfg.Config.Model,
		Steps:          out.Steps,
		Duration:       time.Since(start),

		ReportRejections: out.ReportRejections,
		LastReportIssues: out.LastReportIssues,
	}, nil
}
