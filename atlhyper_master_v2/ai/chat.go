// atlhyper_master_v2/ai/chat.go
// 对话：一次提问从收下到收尾（工具循环在 tool_loop.go，对话自己的部分在 chat_flow.go，落库在 chat_store.go）
package ai

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/llm"
	"AtlHyper/atlhyper_master_v2/ai/modeltime"
	"AtlHyper/atlhyper_master_v2/ai/prompts"
	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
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

	// 4. 转换为 LLM 消息格式：工具结果按这一次提问人的权限与保留期裁剪；没存全的一轮（中途停下、写库失败、进程重启）补成接口收的样子，
	// 否则各家接口都拒收，这个对话就再也问不下去
	messages := llm.RepairHistory(s.replayMessages(ctx, dbMsgs, req.Allow, time.Now()))

	// 5. 追加用户消息：疑似凭据换成占位，现在的时刻、设备时区与回答的语言附在后面。都只在发给模型的这一条里，落库的是原话
	asked, redacted := toolbase.ScrubPromptCounted(ctx, toolbase.ChannelChat, "question", req.Message)
	content := modeltime.Localize(asked, askerZone(req.TimeZone)) + prompts.AskerLine(req.TimeZone, time.Now(), req.Language)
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
	if err := s.msgRepo.Create(context.WithoutCancel(ctx), userMsg); err != nil {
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
		if redacted > 0 {
			ch <- &ChatChunk{Type: "question", Redacted: redacted}
		}
		s.chatLoop(chatCtx, req.ClusterID, req.ConversationID, caller, messages, ch, userSaved)
	}()

	return ch, nil
}

// chatLoop 一次提问：多轮工具调用、流给页面、落库、记账。流总以 done 或 error 收尾（每个出口都发，兜底见下面的 defer）。
// messages 的最后一条是这次的提问，之前的是历史；userSaved = 提问的用户消息存上了没有（没存上时 done 带 notSaved）
func (s *aiServiceImpl) chatLoop(ctx context.Context, clusterID string, convID int64, caller toolbase.Caller, messages []llm.Message, ch chan<- *ChatChunk, userSaved bool) {
	startTime := time.Now()
	terminated := false // 已发 done 或 error
	defer func() {
		if !terminated {
			sendError(ch, CodeInterrupted) // 没有走到任何收尾的出口：按回答中断告诉前端，⛔ 不让流无声结束
		}
	}()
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
	agentErr := error(llm.ErrStreamIncomplete) // 没走到收尾的出口
	defer func() { agent.end(agentErr) }()

	log.Info("对话开始", "conv", convID, "provider", roleCfg.Provider, "model", roleCfg.Model, "contextWindow", roleCfg.ContextWindow)

	maxToolResult := toolResultMaxLen(roleCfg.ContextWindow)
	model := &modelMeter{client: llmClient}
	flow := &chatFlow{s: s, ch: ch, clusterID: clusterID, convID: convID, window: NewContextManager(roleCfg.ContextWindow),
		question: len(messages) - 1, maxStored: maxToolResult, notSaved: !userSaved}
	loop := &toolLoop{
		model: model, flow: flow, exec: s.toolExecutor(caller, clusterID),
		systemPrompt:  prompts.BuildChatPrompt(MaxToolCallsPerRound), // 整个对话里逐字不变（缓存断点打在它上面）
		tools:         s.toolDefinitions(caller),                     // 已注册 ∩ 调用者看得见 ∩ 通道放行
		maxToolResult: maxToolResult,
		maxRounds:     chatMaxRounds,
		closing:       chatClosing,
	}
	out, err := loop.run(ctx, messages)

	// 用量记账：不论答完、出错还是被停止。答完时在发 done 之前记，让前端收到 done 后重取的统计是新的
	settle := func() {
		acctCtx := context.WithoutCancel(ctx) // 用户点了停止，已经花掉的用量照样要写进库
		s.accumulateConversationStats(acctCtx, convID, model.usage.InputTokens, model.usage.OutputTokens, flow.calls)
		s.RecordUsage(acctCtx, RoleChat, roleCfg.ProviderID, model.usage)
	}

	if err != nil {
		agentErr = err
		settle()
		if ctx.Err() != nil { // 用户停止或对话整体超时：不是提供商的问题
			log.Info("对话被中止", "conv", convID, "err", ctx.Err())
			fail(stoppedCode(ctx), ctx.Err())
			return
		}
		code := ErrorCode(err)
		log.Error("调用模型出错", "conv", convID, "provider", roleCfg.Provider, "code", code, "err", err)
		s.markProviderError(ctx, roleCfg.ProviderID, code)
		fail(code, err)
		return
	}

	end := out.End // 这次回答为什么停（ChatEnds）；最后一轮没写文字的按没有结论
	if end == EndAnswered && strings.TrimSpace(out.Text) == "" {
		end = EndNoAnswer
	}
	refs := s.resolveRefs(ctx, clusterID, caller.Allow, flow.cited)
	if refs != nil {
		ch <- &ChatChunk{Type: "refs", Refs: refs}
	}
	// 结束原因与「前面有没存上的」随最终回答存下（刷新后照样看得到）；最终回答本身没存上时只在流里
	flow.saved(s.persistFinalAssistantMessage(context.WithoutCancel(ctx), convID, out.Text, refs, end, flow.notSaved))
	settle()
	if end != EndOutputTruncated && end != EndContentFiltered {
		s.clearProviderError(ctx, roleCfg.ProviderID) // 模型正常答完（含没有结论）：清掉之前留下的错误状态
	}
	agentErr, terminated = nil, true
	ch <- &ChatChunk{
		Type: "done",
		Stats: &ChatStats{
			Rounds:         flow.rounds, // 只统计有 Tool 调用的轮次
			TotalToolCalls: flow.calls,
			InputTokens:    model.usage.InputTokens,
			OutputTokens:   model.usage.OutputTokens,
		},
		End:      end,
		NotSaved: flow.notSaved,
	}
	log.Info("对话完成",
		"conv", convID,
		"end", end,
		"notSaved", flow.notSaved,
		"rounds", flow.rounds,
		"tools", flow.calls,
		"tokens", model.usage.InputTokens+model.usage.OutputTokens,
		"duration", logger.Duration(time.Since(startTime)),
	)
}

// stoppedCode 对话的上下文结束时发给前端的错误码：整体超时为超时，其余（用户停止）为回答中断
func stoppedCode(ctx context.Context) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return CodeTimeout
	}
	return CodeInterrupted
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

// askerZone 提问人的时区：没给设备时区时按 UTC（与提问时那一行同一个说法）
func askerZone(loc *time.Location) *time.Location {
	if loc == nil {
		return time.UTC
	}
	return loc
}
