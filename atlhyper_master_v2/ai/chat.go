// atlhyper_master_v2/ai/chat.go
// Chat 核心逻辑
// 多轮 Tool Calling 循环 + SSE channel
package ai

import (
	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/toolbase/scrub"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/common/truncate"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/llm"
	"AtlHyper/atlhyper_master_v2/ai/modeltime"
	"AtlHyper/atlhyper_master_v2/ai/prompts"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/apm"
)

var log = logger.Module("AI-Chat")

const maxToolRounds = 5             // 最大 Tool 调用轮数
const chatTimeout = 3 * time.Minute // Chat 全局超时
const maxHistoryMessages = 20       // 最大历史消息加载数

// Chat 发送消息并获取流式响应
func (s *aiServiceImpl) Chat(ctx context.Context, req *ChatRequest) (<-chan *ChatChunk, error) {
	// 1. 获取对话信息（只能续聊自己的会话）
	if _, err := s.ownedConversation(ctx, req.UserID, req.ConversationID); err != nil {
		return nil, err
	}

	// 告警分析：用户消息由后端按界面语言拼
	if len(req.Alerts) > 0 {
		req.Message = prompts.BuildAlertAnalysisMessage(req.Alerts, req.Language)
	}
	if req.Message == "" {
		return nil, ErrEmptyMessage
	}

	// 2. 加载历史消息
	dbMsgs, err := s.msgRepo.ListByConversation(ctx, req.ConversationID)
	if err != nil {
		return nil, fmt.Errorf("加载历史消息失败: %w", err)
	}

	// 3. 限制历史消息数量：只保留最近的若干整轮（不从一轮中间切，否则工具结果会失去它的调用）
	if len(dbMsgs) > maxHistoryMessages {
		dbMsgs = dbMsgs[recentTurnsStart(len(dbMsgs), maxHistoryMessages, func(i int) string { return dbMsgs[i].Role }):]
	}

	// 4. 转换为 LLM 消息格式：工具结果按这一次提问人的权限与保留期裁剪
	messages := s.replayMessages(ctx, dbMsgs, req.Allow, time.Now())

	// 5. 追加用户消息（现在的时刻、设备时区与回答的语言只附在发给模型的这一条里，落库的是原话）
	content := modeltime.Localize(req.Message, askerZone(req.TimeZone)) + prompts.AskerLine(req.TimeZone, time.Now(), req.Language)
	messages = append(messages, llm.Message{
		Role:    "user",
		Content: content,
	})

	// 6. 持久化用户消息
	userMsg := &database.AIMessage{
		ConversationID: req.ConversationID,
		Role:           "user",
		Content:        req.Message,
		CreatedAt:      time.Now(),
	}
	userSaved := true
	if err := s.msgRepo.Create(ctx, userMsg); err != nil {
		log.Warn("持久化用户消息失败", "err", err)
		userSaved = false
	}

	// 7. 启动异步 Chat 循环（带全局超时）：工具按提问人本人当前的权限执行
	caller := toolbase.Caller{
		Actor:   toolbase.UserActor(req.UserID, req.Username, req.Level),
		Channel: toolbase.ChannelChat,
		Allow:   req.Allow,
		Via:     toolbase.ViaConversation(req.ConversationID),
		// 工具返回的时间与提问时那一行同一个时区（没给设备时区时那一行写 UTC）
		TimeZone: askerZone(req.TimeZone),
		// 每轮提问一份：读代码的调用上限等在这一轮的各次工具调用之间共用
		Run: toolkit.NewRun(),
	}
	chatCtx, cancel := context.WithTimeout(ctx, chatTimeout)
	ch := make(chan *ChatChunk, 64)
	go func() {
		defer close(ch)
		defer cancel()
		s.chatLoop(chatCtx, req.ClusterID, req.ConversationID, caller, messages, ch, userSaved)
	}()

	return ch, nil
}

// chatLoop 多轮 Tool Calling 循环。流总以 done 或 error 收尾（每个出口都发，兜底见下面的 defer）；
// userSaved = 这次提问的用户消息存上了没有（没存上时 done 带 notSaved）
func (s *aiServiceImpl) chatLoop(ctx context.Context, clusterID string, convID int64, caller toolbase.Caller, messages []llm.Message, ch chan<- *ChatChunk, userSaved bool) {
	allow := caller.Allow
	startTime := time.Now()
	notSaved := !userSaved // 这一次有没存进库的（提问、带工具调用的各轮、工具结果、最终回答）
	terminated := false    // 已发 done 或 error
	defer func() {
		if !terminated {
			sendError(ch, CodeInterrupted) // 没有走到任何收尾的出口：按回答中断告诉前端，⛔ 不让流无声结束
		}
	}()
	// fail 发错误分段并记下已收尾
	fail := func(code string, err error) {
		terminated = true
		sendErrorFor(ch, code, err)
	}

	// 每次 Chat 从 DB 获取最新配置并创建 LLM Client（支持热更新）
	roleCfg, err := s.loadAIConfigForRole(ctx, RoleChat)
	if err != nil {
		log.Warn("对话没有可用的 AI 配置", "err", err)
		fail(configErrorCode(err), err)
		return
	}

	llmClient, err := s.createClient(roleCfg.Config)
	if err != nil {
		s.recordProviderError(ctx, roleCfg.ProviderID, CodeConfig, err)
		fail(CodeConfig, err)
		return
	}
	defer llmClient.Close()

	// 这次提问记一段 invoke_agent（每一轮问模型、每次工具调用都是它下面的段）
	ctx, agent := startAgentSpan(ctx, apm.GenAIAgentInvestigate, roleCfg.Config, convID, "")
	var agentErr error // 问模型失败的原因
	finished := false
	defer func() {
		if !finished && agentErr == nil {
			agentErr = ctx.Err() // 用户停止或对话整体超时
		}
		if !finished && agentErr == nil {
			agentErr = llm.ErrStreamIncomplete // 没有正常收尾的其它出口
		}
		agent.end(agentErr)
	}()

	// 根据 Provider 上下文窗口创建 ContextManager
	ctxMgr := NewContextManager(roleCfg.ContextWindow)
	maxToolResult := toolResultMaxLen(roleCfg.ContextWindow)

	log.Info("对话开始",
		"conv", convID,
		"provider", roleCfg.Provider,
		"model", roleCfg.Model,
		"contextWindow", roleCfg.ContextWindow,
	)

	// 系统提示词在整个对话里逐字不变（缓存断点打在它上面）；轮次预算附在每轮最后一条工具结果上
	systemPrompt := prompts.BuildChatPrompt(MaxToolCallsPerRound)
	tools := s.toolDefinitions(caller) // 已注册 ∩ 调用者看得见 ∩ 通道放行

	var finalText string      // 最终回答：最后一次调模型的正文（前几轮的正文已随各自的工具调用落库）
	var totalToolCalls int    // 统计总指令数
	var toolRounds int        // 统计有 Tool 调用的轮次（用户关心的）
	var totalInputTokens int  // 累计输入 Token
	var totalOutputTokens int // 累计输出 Token
	var totalCacheRead int    // 累计输入里读缓存的部分（预算单独记）
	callRound := 0            // 第几次调模型（流里的 round）
	var cited []toolkit.Ref   // 成功的工具调用查过的对象（按先后），回答结束时取成「引用的数据」

	// 用量记账：只要调过模型，不论成功、出错还是被中途停止都记一次（预算与对话统计）。
	// 成功时在发 done 之前记，让前端收到 done 后重取的统计是新的；其余出口由 defer 兜底。
	// 用不随请求取消的 ctx：用户点了停止，已经花掉的用量照样要写进库
	modelCalled := false
	settleUsage := sync.OnceFunc(func() {
		if !modelCalled {
			return
		}
		acctCtx := context.WithoutCancel(ctx)
		s.accumulateConversationStats(acctCtx, convID, totalInputTokens, totalOutputTokens, totalToolCalls)
		s.RecordUsage(acctCtx, RoleChat, roleCfg.ProviderID, llm.Usage{InputTokens: totalInputTokens, OutputTokens: totalOutputTokens, CacheReadInputTokens: totalCacheRead})
	})
	defer settleUsage()

	// readRound 调一次模型并读完这一轮（文字边收边转给前端）；失败时已发出错误分段
	readRound := func(req *llm.Request) (llm.StreamResult, bool) {
		modelCalled = true
		callRound++
		round := callRound
		stream, err := llmClient.ChatStream(ctx, req)
		if err != nil {
			agentErr = err
			if ctx.Err() != nil { // 用户停止或对话整体超时：不是提供商的问题
				log.Info("对话被中止", "conv", convID, "err", ctx.Err())
				fail(stoppedCode(ctx), ctx.Err())
				return llm.StreamResult{}, false
			}
			code := ErrorCode(err)
			log.Error("调用模型失败", "conv", convID, "provider", roleCfg.Provider, "code", code, "err", err)
			s.markProviderError(ctx, roleCfg.ProviderID, code)
			fail(code, err)
			return llm.StreamResult{}, false
		}
		res, err := llm.ReadStream(ctx, stream, func(text string) {
			ch <- &ChatChunk{Type: "text", Round: round, Content: text}
		})
		if res.Usage != nil {
			totalInputTokens += res.Usage.InputTokens
			totalOutputTokens += res.Usage.OutputTokens
			totalCacheRead += res.Usage.CacheReadInputTokens
		}
		if err != nil {
			agentErr = err
			switch {
			case ctx.Err() != nil:
				log.Info("对话被中止", "conv", convID, "err", ctx.Err())
				fail(stoppedCode(ctx), ctx.Err())
			default:
				code := ErrorCode(err)
				log.Error("模型的流出错", "conv", convID, "provider", roleCfg.Provider, "code", code, "err", err)
				s.markProviderError(ctx, roleCfg.ProviderID, code)
				fail(code, err)
			}
			return res, false
		}
		return res, true
	}

	// fit 发送前按轮裁剪历史；裁剪了就告诉前端（下一次调模型那一轮）
	fit := func() []llm.Message {
		fitted, truncated := ctxMgr.FitMessages(systemPrompt, messages)
		if truncated {
			log.Warn("上下文超限，已按轮裁剪历史消息",
				"original", len(messages), "fitted", len(fitted),
				"provider", roleCfg.Provider, "contextWindow", roleCfg.ContextWindow)
			ch <- &ChatChunk{Type: "notice", Round: callRound + 1, Notice: NoticeHistoryTrimmed}
		}
		return fitted
	}

	// finish 正常收尾：end 是这次回答为什么停（ChatEnds）；最后一轮没写文字的按没有结论
	finish := func(end AnalyzeEnd) {
		finished, terminated = true, true
		if end == EndAnswered && strings.TrimSpace(finalText) == "" {
			end = EndNoAnswer
		}
		refs := s.resolveRefs(ctx, clusterID, allow, cited)
		if refs != nil {
			ch <- &ChatChunk{Type: "refs", Refs: refs}
		}
		// 结束原因与「前面有没存上的」随最终回答存下（刷新后照样看得到）；最终回答本身没存上时只在流里
		if err := s.persistFinalAssistantMessage(ctx, convID, finalText, refs, end, notSaved); err != nil {
			notSaved = true
		}
		settleUsage()
		if end != EndOutputTruncated && end != EndContentFiltered {
			s.clearProviderError(ctx, roleCfg.ProviderID) // 模型正常答完（含没有结论）：清掉之前留下的错误状态
		}
		ch <- &ChatChunk{
			Type: "done",
			Stats: &ChatStats{
				Rounds:         toolRounds, // 只统计有 Tool 调用的轮次
				TotalToolCalls: totalToolCalls,
				InputTokens:    totalInputTokens,
				OutputTokens:   totalOutputTokens,
			},
			End:      end,
			NotSaved: notSaved,
		}
		log.Info("对话完成",
			"conv", convID,
			"end", end,
			"notSaved", notSaved,
			"rounds", toolRounds,
			"tools", totalToolCalls,
			"tokens", totalInputTokens+totalOutputTokens,
			"duration", logger.Duration(time.Since(startTime)),
		)
	}
	// saved 一次落库的结果：失败记进 notSaved
	saved := func(err error) {
		if err != nil {
			notSaved = true
		}
	}

	for round := 0; round < maxToolRounds; round++ {
		res, ok := readRound(&llm.Request{SystemPrompt: systemPrompt, Messages: fit(), Tools: tools})
		if !ok {
			return
		}
		text, toolCalls := res.Text, res.ToolCalls

		// 输出到了上限或被安全审核拦下：这一轮的工具一个都不执行（参数可能是半截的），已经写出的文字作为回答、标明为什么停
		if end := endOfStop(res.FinishReason); end != "" {
			finalText = text
			finish(end)
			return
		}
		// 没有 Tool Call → 这一轮的正文就是最终回答
		if len(toolCalls) == 0 {
			finalText = text
			finish(EndAnswered)
			return
		}

		toolRounds++ // 只有有 Tool 调用时才算一轮
		if len(toolCalls) > MaxToolCallsPerRound {
			toolCalls = toolCalls[:MaxToolCallsPerRound]
			ch <- &ChatChunk{Type: "notice", Round: callRound, Notice: NoticeToolCallsCapped}
		}
		totalToolCalls += len(toolCalls)

		messages = append(messages, llm.Message{
			Role:         "assistant",
			Content:      text,
			ToolCalls:    toolCalls,
			ProviderTurn: res.ProviderTurn, // 整轮回答原样带回（如 Claude 的思考块），不落库
		})
		// 先保存带 tool_use 的 assistant 消息：Anthropic 要求 tool_use 之后紧跟 tool_result
		saved(s.persistAssistantWithToolCalls(ctx, convID, text, toolCalls))

		remaining := maxToolRounds - round - 1
		for i := range toolCalls {
			tc := toolCalls[i]
			ch <- &ChatChunk{Type: "tool_call", Round: callRound, CallID: tc.ID, Tool: tc.Name, Params: tc.Params, Target: s.callTarget(ctx, clusterID, tc.Params)}

			res, err := s.invokeTool(ctx, caller, clusterID, &tc)
			isError := err != nil
			var result string
			var stored *toolbase.Stored
			var withheld *toolbase.Withheld
			var held *toolbase.WithheldError
			errorKind := ""
			switch {
			case errors.As(err, &held):
				// 不交给 AI（没有执行）：模型拿到哪一类没交出、改看什么；页面按原因出文案；库里存占位（带要的权限与档）
				result = held.Error()
				w := held.Withheld
				withheld = &w
				stored = &toolbase.Stored{Access: held.Access, Label: held.Label, Withheld: &w, CreatedAt: time.Now()}
			case isError:
				result = fmt.Sprintf("Tool 执行失败: %v", err)
				errorKind = toolErrorType(err)
			default:
				result = res.ForModel
				cited = append(cited, res.Refs...)
				// 带图的结果：图推给前端，模型只拿到那一句；存不存照留存策略
				if len(res.Figure) > 0 {
					ch <- &ChatChunk{Type: "figure", Round: callRound, CallID: tc.ID, Tool: tc.Name, Figure: res.Figure}
				}
			}
			chunk := &ChatChunk{
				Type: "tool_result", Round: callRound, CallID: tc.ID, Tool: tc.Name,
				Content: clipToolResult(result, 4000), IsError: isError, ErrorKind: errorKind, Withheld: withheld,
			}
			if res != nil {
				chunk.Redacted, chunk.Narrowed = scrub.Total(res.Redactions), res.Narrowed.OrNil()
			}
			ch <- chunk

			// 落库的是干净的结果（按留存策略：凭据档只存占位）；本次请求的记录里，本轮最后一条结果附上轮次预算（之后几轮原样保留，前缀不变）
			toolResult := &llm.ToolResult{CallID: tc.ID, Name: tc.Name, Content: clipToolResult(result, maxToolResult), IsError: isError, ErrorKind: errorKind}
			if res != nil {
				st := res.Stored(time.Now())
				st.Content = clipToolResult(st.Content, maxToolResult)
				stored = &st
			}
			saved(s.persistToolResultMessage(ctx, convID, toolResult, stored))
			inRequest := *toolResult
			if i == len(toolCalls)-1 {
				inRequest.Content += roundBudgetHint(remaining)
			}
			messages = append(messages, llm.Message{Role: "tool", ToolResult: &inRequest})
		}
	}

	// 轮次用尽：工具清单照旧给（中途换清单会让之前各轮的思考块失效，Anthropic 直接 400），最后一条工具结果上已附「已用完」。
	// 模型还要调工具时不执行、回它「已用完」，再要一次文字结论（至多一次）
	for attempt := 0; ; attempt++ {
		res, ok := readRound(&llm.Request{SystemPrompt: systemPrompt, Messages: fit(), Tools: tools})
		if !ok {
			return
		}
		if end := endOfStop(res.FinishReason); end != "" {
			finalText = res.Text
			finish(end)
			return
		}
		if len(res.ToolCalls) == 0 {
			finalText = res.Text
			finish(EndAnswered)
			return
		}
		if attempt > 0 {
			// 回了「已用完」之后仍只要调工具：没有结论（写出的文字照存，页面标明没有结论）
			finalText = res.Text
			finish(EndNoAnswer)
			return
		}
		messages = append(messages, llm.Message{Role: "assistant", Content: res.Text, ToolCalls: res.ToolCalls, ProviderTurn: res.ProviderTurn})
		saved(s.persistAssistantWithToolCalls(ctx, convID, res.Text, res.ToolCalls))
		for _, tc := range res.ToolCalls {
			ch <- &ChatChunk{Type: "tool_call", Round: callRound, CallID: tc.ID, Tool: tc.Name, Params: tc.Params, Target: s.callTarget(ctx, clusterID, tc.Params)}
			refused := &llm.ToolResult{CallID: tc.ID, Name: tc.Name, Content: toolBudgetSpent, IsError: true}
			ch <- &ChatChunk{Type: "tool_result", Round: callRound, CallID: tc.ID, Tool: tc.Name, Content: toolBudgetSpent, IsError: true}
			saved(s.persistToolResultMessage(ctx, convID, refused, nil))
			messages = append(messages, llm.Message{Role: "tool", ToolResult: refused})
		}
	}
}

// stoppedCode 对话的上下文结束时发给前端的错误码：整体超时为超时，其余（用户停止）为回答中断
func stoppedCode(ctx context.Context) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return CodeTimeout
	}
	return CodeInterrupted
}

// toolBudgetSpent 轮次用尽后模型仍调工具时回给它的话（不执行）
const toolBudgetSpent = "工具调用次数已用完，这次调用没有执行。请根据已获取的信息直接给出结论。"

// roundBudgetHint 附在一轮最后一条工具结果上的轮次预算（系统提示词保持逐字不变）
func roundBudgetHint(remaining int) string {
	if remaining <= 0 {
		return "\n\n[系统提示] 工具调用次数已用完。请根据已获取的信息给出分析结论，不要再调用工具。"
	}
	return fmt.Sprintf("\n\n[系统提示] 你还有 %d 次工具调用机会（每次可并行调用多个工具），请在用完前完成分析。", remaining)
}

// refsTimeout 回答结束时取引用的上限（多数在内存与库里，毫秒级；Pod 的内存曲线经 Agent 取，超时就不带曲线）
const refsTimeout = 5 * time.Second

// resolveRefs 没有注入取法、或没有查过任何对象时为 nil（不发 refs 分段、不存）
func (s *aiServiceImpl) resolveRefs(ctx context.Context, clusterID string, allow PermissionCheck, cited []toolkit.Ref) *model.ChatRefs {
	if s.refs == nil || len(cited) == 0 {
		return nil
	}
	rctx, cancel := context.WithTimeout(ctx, refsTimeout)
	defer cancel()
	refs := s.refs.ResolveRefs(rctx, clusterID, allow, cited)
	if len(refs.Refs) == 0 && len(refs.Actions) == 0 {
		return nil
	}
	return &refs
}

// persistFinalAssistantMessage 持久化最终的 assistant 消息（纯文本回答，带引用时一起存）；end 是回答为什么停，
// incomplete = 这次提问前面有没存上的（提问、各轮、工具结果）
// tool_use 相关的 assistant 消息已在 persistAssistantWithToolCalls 中保存
func (s *aiServiceImpl) persistFinalAssistantMessage(ctx context.Context, convID int64, content string, refs *model.ChatRefs, end AnalyzeEnd, incomplete bool) error {
	// 只有当有内容时才保存（避免空消息）
	var saveErr error
	if content != "" {
		msg := &database.AIMessage{
			ConversationID:    convID,
			Role:              "assistant",
			Content:           content,
			EndReason:         string(end),
			HistoryIncomplete: incomplete,
			CreatedAt:         time.Now(),
		}
		if refs != nil {
			if b, err := json.Marshal(refs); err == nil {
				msg.Refs = string(b)
			} else {
				log.Warn("引用序列化失败", "conv", convID, "err", err)
			}
		}

		if err := s.msgRepo.Create(ctx, msg); err != nil {
			log.Warn("持久化 assistant 消息失败", "err", err)
			saveErr = err
		}
	}

	// 更新对话 message_count 和 updated_at
	s.updateConversationStats(ctx, convID)
	return saveErr
}

// updateConversationStats 更新对话统计信息
func (s *aiServiceImpl) updateConversationStats(ctx context.Context, convID int64) {
	conv, err := s.convRepo.GetByID(ctx, convID)
	if err == nil && conv != nil {
		// 从实际消息数计算
		msgs, _ := s.msgRepo.ListByConversation(ctx, convID)
		conv.MessageCount = len(msgs)
		conv.UpdatedAt = time.Now()
		s.convRepo.Update(ctx, conv)
	}
}

// accumulateConversationStats 累加对话统计（token、指令数）
func (s *aiServiceImpl) accumulateConversationStats(ctx context.Context, convID int64, inputTokens, outputTokens, toolCalls int) {
	conv, err := s.convRepo.GetByID(ctx, convID)
	if err != nil || conv == nil {
		log.Warn("累加对话统计失败：获取对话失败", "conv", convID, "err", err)
		return
	}

	// 累加统计
	conv.TotalInputTokens += int64(inputTokens)
	conv.TotalOutputTokens += int64(outputTokens)
	conv.TotalToolCalls += toolCalls

	// 更新消息数
	msgs, _ := s.msgRepo.ListByConversation(ctx, convID)
	conv.MessageCount = len(msgs)
	conv.UpdatedAt = time.Now()

	if err := s.convRepo.Update(ctx, conv); err != nil {
		log.Warn("累加对话统计失败：更新对话失败", "conv", convID, "err", err)
	}
}

// persistToolResultMessage 持久化 tool 结果消息（stored 为 nil = 失败或没执行的说明）
// Anthropic 要求 tool_use 后必须有 tool_result，所以必须保存以便历史加载
func (s *aiServiceImpl) persistToolResultMessage(ctx context.Context, convID int64, toolResult *llm.ToolResult, stored *toolbase.Stored) error {
	msg, err := toolMessageRow(convID, *toolResult, stored, time.Now())
	if err != nil {
		log.Warn("序列化 tool 结果失败", "err", err)
		return err
	}
	if err := s.msgRepo.Create(ctx, msg); err != nil {
		log.Warn("持久化 tool 结果消息失败", "err", err)
		return err
	}
	return nil
}

// persistAssistantWithToolCalls 持久化带 tool_use 的 assistant 消息
// 必须在 tool_result 之前保存，以满足 Anthropic API 的消息顺序要求
func (s *aiServiceImpl) persistAssistantWithToolCalls(ctx context.Context, convID int64, content string, toolCalls []llm.ToolCall) error {
	msg := &database.AIMessage{
		ConversationID: convID,
		Role:           "assistant",
		Content:        content,
		CreatedAt:      time.Now(),
	}

	if len(toolCalls) > 0 {
		tcJSON, _ := json.Marshal(toolCalls)
		msg.ToolCalls = string(tcJSON)
	}

	if err := s.msgRepo.Create(ctx, msg); err != nil {
		log.Warn("持久化 assistant(tool_use) 消息失败", "err", err)
		return err
	}
	return nil
}

// storedToolResult 库里 tool 消息的形态：工具结果 + 回答里的图（没有图时不写这个键）
type storedToolResult struct {
	*llm.ToolResult
	Figure json.RawMessage `json:"figure,omitempty"`
	// ViewAt 没交给 AI 的一步：人到资源页上哪个对象去看（随占位存下）
	ViewAt *model.AIToolViewAt `json:"viewAt,omitempty"`
}

// storedRefs 库里最终回答带的引用；没有或解析不了为 nil
func storedRefs(m *database.AIMessage) *model.ChatRefs {
	if m.Role != "assistant" || m.Refs == "" {
		return nil
	}
	var refs model.ChatRefs
	if err := json.Unmarshal([]byte(m.Refs), &refs); err != nil {
		log.Warn("库里的引用解析失败", "message", m.ID, "err", err)
		return nil
	}
	return &refs
}

// storedFigure 库里一条 tool 消息带的图；没有为 nil
func storedFigure(m *database.AIMessage) json.RawMessage {
	if m.Role != "tool" || m.Content == "" {
		return nil
	}
	var s struct {
		Figure json.RawMessage `json:"figure"`
	}
	if json.Unmarshal([]byte(m.Content), &s) != nil || len(s.Figure) == 0 {
		return nil
	}
	return s.Figure
}

// storedViewAt 库里一条没交给 AI 的工具结果存下的「到资源页查看」；没有为 nil
func storedViewAt(m *database.AIMessage) *model.AIToolViewAt {
	if m.Role != "tool" || m.Content == "" {
		return nil
	}
	var s struct {
		ViewAt *model.AIToolViewAt `json:"viewAt"`
	}
	if json.Unmarshal([]byte(m.Content), &s) != nil {
		return nil
	}
	return s.ViewAt
}

// decodeStoredMessage 库里的一条消息 → 结构化形态：assistant 的工具调用、tool 消息的结果在库里以 JSON 存放。
// 读旧数据时字段名大小写不敏感（旧行的键是 Go 字段名）
func decodeStoredMessage(m *database.AIMessage) llm.Message {
	msg := llm.Message{Role: m.Role, Content: m.Content}
	if m.Role == "assistant" && m.ToolCalls != "" {
		var tcs []llm.ToolCall
		if err := json.Unmarshal([]byte(m.ToolCalls), &tcs); err == nil {
			msg.ToolCalls = tcs
		} else {
			log.Warn("库里的工具调用解析失败", "message", m.ID, "err", err)
		}
	}
	if m.Role == "tool" && m.Content != "" {
		var tr llm.ToolResult
		if err := json.Unmarshal([]byte(m.Content), &tr); err == nil {
			msg.ToolResult = &tr
			msg.Content = "" // 结果在 ToolResult 里
		} else {
			log.Warn("库里的工具结果解析失败", "message", m.ID, "err", err)
		}
	}
	return msg
}

// sendError 发送错误分段：错误码 + 通用说明（原始错误由调用处记日志，⛔ 不发给前端）
func sendError(ch chan<- *ChatChunk, code string) {
	ch <- &ChatChunk{Type: "error", Code: code, Content: errorSummary(code)}
}

// sendErrorFor 同 sendError；额度用完时另带是哪个用途、哪个周期、什么时候恢复（从错误的结构化字段取）
func sendErrorFor(ch chan<- *ChatChunk, code string, err error) {
	chunk := &ChatChunk{Type: "error", Code: code, Content: errorSummary(code)}
	var exhausted *BudgetExhaustedError
	if errors.As(err, &exhausted) {
		e := exhausted.Exhaustion
		chunk.Budget = &e
	}
	ch <- chunk
}

// clipToolResult 工具结果按字符截断后交给模型
func clipToolResult(s string, maxLen int) string {
	return truncate.Runes(s, maxLen, "...(已截断)")
}

// toolDefinitions 发给模型的工具清单（底座没接上时一个也不给）
func (s *aiServiceImpl) toolDefinitions(c toolbase.Caller) []llm.ToolDefinition {
	if s.base == nil {
		return nil
	}
	return s.base.Definitions(c)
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

// askerZone 提问人的时区：没给设备时区时按 UTC（与提问时那一行同一个说法）
func askerZone(loc *time.Location) *time.Location {
	if loc == nil {
		return time.UTC
	}
	return loc
}
