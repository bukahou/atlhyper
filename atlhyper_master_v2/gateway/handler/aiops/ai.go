// atlhyper_master_v2/gateway/handler/ai.go
// AI 对话 API Handler
// 提供会话 CRUD + SSE 流式 Chat
package aiops

import (
	"context"

	"AtlHyper/atlhyper_master_v2/ai/prompts"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	aiPkg "AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/common/logger"
)

var aiLog = logger.Module("AI-Handler")

// AIHandler AI Handler
type AIHandler struct {
	aiService aiPkg.AIService
	// conversationRetention 多久没再提问的对话自动删除（<= 0 不清理），随列表下发给页面照着说
	conversationRetention time.Duration
}

// NewAIHandler 创建 AIHandler
func NewAIHandler(aiService aiPkg.AIService, conversationRetention time.Duration) *AIHandler {
	return &AIHandler{aiService: aiService, conversationRetention: conversationRetention}
}

// conversationListResponse GET /api/v2/ai/conversations
type conversationListResponse struct {
	Conversations []*aiPkg.Conversation `json:"conversations"`
	// RetentionDays 多少天没再提问的对话会自动删除；0 = 不清理
	RetentionDays int `json:"retentionDays"`
	// ChatReady 有没有给对话分配模型：能提问的人（1 级起）看不了 AI 设置，由列表带给页面，没有时页面说明而不是给一个用不了的输入框
	ChatReady bool `json:"chatReady"`
}

// ==================== 对话管理 ====================

// createConversationRequest 创建对话请求
type createConversationRequest struct {
	ClusterID string `json:"clusterId"`
	Title     string `json:"title"`
}

// Conversations 处理 /api/v2/ai/conversations
// POST: 创建对话, GET: 列表
func (h *AIHandler) Conversations(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		h.createConversation(w, r)
	case http.MethodGet:
		h.listConversations(w, r)
	default:
		handler.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// createConversation 创建对话
func (h *AIHandler) createConversation(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.GetUserID(r.Context())
	if !ok {
		handler.WriteError(w, http.StatusUnauthorized, "未获取到用户信息")
		return
	}

	var req createConversationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "invalid request body")
		return
	}

	if req.ClusterID == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "cluster_id required")
		return
	}

	title := req.Title
	if strings.TrimSpace(title) == "" {
		title = "新对话"
	}

	conv, err := h.aiService.CreateConversation(r.Context(), userID, req.ClusterID, title)
	if err != nil {
		handler.WriteInternalError(w, "新建对话失败", err)
		return
	}

	handler.WriteJSON(w, http.StatusCreated, conv)
}

// listConversations 获取对话列表
func (h *AIHandler) listConversations(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.GetUserID(r.Context())
	if !ok {
		handler.WriteError(w, http.StatusUnauthorized, "未获取到用户信息")
		return
	}

	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

	convs, err := h.aiService.GetConversations(r.Context(), userID, limit, offset)
	if err != nil {
		handler.WriteInternalError(w, "读取对话失败", err)
		return
	}
	if convs == nil {
		convs = []*aiPkg.Conversation{}
	}

	handler.WriteJSON(w, http.StatusOK, conversationListResponse{Conversations: convs, RetentionDays: handler.RetentionDays(h.conversationRetention), ChatReady: h.chatReady(r.Context())})
}

// chatReady 有没有给对话分配模型。只有确实没分配才算没准备好：额度用完、读不到设置等照常让人问，提问时说是什么原因
func (h *AIHandler) chatReady(ctx context.Context) bool {
	_, err := h.aiService.RouteRole(ctx, aiPkg.RoleChat)
	return !errors.Is(err, aiPkg.ErrRoleNotAssigned)
}

// ConversationMessages GET /api/v2/ai/conversations/{id}/messages
func (h *AIHandler) ConversationMessages(w http.ResponseWriter, r *http.Request) {
	if convID, ok := conversationIDOf(w, r); ok {
		h.getMessages(w, r, convID)
	}
}

// DeleteConversation DELETE /api/v2/ai/conversations/{id}
func (h *AIHandler) DeleteConversation(w http.ResponseWriter, r *http.Request) {
	if convID, ok := conversationIDOf(w, r); ok {
		h.deleteConversation(w, r, convID)
	}
}

// conversationIDOf 路径里的对话编号；不是正整数时已写出 400
func conversationIDOf(w http.ResponseWriter, r *http.Request) (int64, bool) {
	convID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || convID <= 0 {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "invalid conversation id")
		return 0, false
	}
	return convID, true
}

// getMessages 获取对话消息
func (h *AIHandler) getMessages(w http.ResponseWriter, r *http.Request, convID int64) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	userID, ok := middleware.GetUserID(r.Context())
	if !ok {
		handler.WriteError(w, http.StatusUnauthorized, "未获取到用户信息")
		return
	}

	// 工具结果按看的人现在的权限裁剪（降级后旧对话里看不到的那几步显示原因）
	level := middleware.GetPrincipal(r.Context()).Level
	msgs, err := h.aiService.GetMessages(r.Context(), userID, convID, func(p string) bool {
		return middleware.Allowed(level, middleware.Permission(p))
	})
	if err != nil {
		writeConversationError(w, err)
		return
	}

	handler.WriteJSON(w, http.StatusOK, msgs)
}

// deleteConversation 删除对话（所需权限在路由表声明：ai.conversation.delete）
func (h *AIHandler) deleteConversation(w http.ResponseWriter, r *http.Request, convID int64) {
	userID, ok := middleware.GetUserID(r.Context())
	if !ok {
		handler.WriteError(w, http.StatusUnauthorized, "未获取到用户信息")
		return
	}

	if err := h.aiService.DeleteConversation(r.Context(), userID, convID); err != nil {
		writeConversationError(w, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// ==================== Chat (SSE) ====================

// chatRequest Chat 请求
type chatRequest struct {
	ConversationID int64  `json:"conversationId"`
	ClusterID      string `json:"clusterId"`
	Message        string `json:"message"`
	// Alerts 告警分析（与 message 二选一）：只传结构化的告警，提示词由后端按 language 拼
	Alerts   []prompts.Alert `json:"alerts"`
	Language string          `json:"language"`
	// TimeZone 提问人设备的时区（IANA 名）：只附在这一次发给模型的消息里，回答里的时间按它写；不带时回答写明 UTC
	TimeZone string `json:"timeZone"`
}

// Chat 处理 /api/v2/ai/chat (SSE 流式响应)
func (h *AIHandler) Chat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		handler.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	userID, ok := middleware.GetUserID(r.Context())
	if !ok {
		handler.WriteError(w, http.StatusUnauthorized, "未获取到用户信息")
		return
	}

	var req chatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "invalid request body")
		return
	}

	if req.ConversationID == 0 || (req.Message == "" && len(req.Alerts) == 0) {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "conversationId and message (or alerts) required")
		return
	}
	if len(req.Alerts) > prompts.MaxAlertsPerAnalysis {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, fmt.Sprintf("alerts 最多 %d 条", prompts.MaxAlertsPerAnalysis))
		return
	}

	var asker *time.Location
	if req.TimeZone != "" {
		loc, err := handler.ParseTimeZone(req.TimeZone)
		if err != nil {
			handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "timeZone 要用 IANA 时区名，如 Asia/Tokyo")
			return
		}
		asker = loc
	}

	// 调用 AIService.Chat
	// 工具结果会出现在回复里，所以工具按调用者本人的权限过滤（与网关同名接口一致）
	principal := middleware.GetPrincipal(r.Context())
	level := principal.Level
	ch, err := h.aiService.Chat(r.Context(), &aiPkg.ChatRequest{
		ConversationID: req.ConversationID,
		ClusterID:      req.ClusterID,
		UserID:         userID,
		Username:       principal.Username,
		Level:          level,
		Message:        req.Message,
		Alerts:         req.Alerts,
		Language:       req.Language,
		TimeZone:       asker,
		Allow: func(p string) bool {
			return middleware.Allowed(level, middleware.Permission(p))
		},
	})
	if err != nil {
		writeConversationError(w, err)
		return
	}

	// 设置 SSE headers
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no") // nginx 禁用缓冲

	// 流式输出（逐块续期写超时、空闲时发心跳，见 streamSSE）
	chunkCount := streamSSE(w, ch, sseHeartbeatInterval)

	aiLog.Debug("SSE 流结束", "conv", req.ConversationID, "user", userID, "chunks", chunkCount)
}

// writeConversationError 会话不存在与不属于当前用户同样返回 404（不暴露别人的会话是否存在）
func writeConversationError(w http.ResponseWriter, err error) {
	if errors.Is(err, aiPkg.ErrConversationNotFound) {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, err.Error())
		return
	}
	if errors.Is(err, aiPkg.ErrEmptyMessage) {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
		return
	}
	handler.WriteInternalError(w, "处理对话失败", err)
}
