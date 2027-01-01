// AI Dialect 里写法通用的语句 (AIConversation + AIMessage)
package portable

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// ==================== AIConversation Dialect ====================

type aiConversationDialect struct{}

func (d *aiConversationDialect) Insert(conv *database.AIConversation) (string, []any) {
	query := `INSERT INTO ai_conversations (user_id, cluster_id, title, message_count, total_input_tokens, total_output_tokens, total_tool_calls, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`
	args := []any{
		conv.UserID, conv.ClusterID, conv.Title, conv.MessageCount,
		conv.TotalInputTokens, conv.TotalOutputTokens, conv.TotalToolCalls,
		UTCStamp(conv.CreatedAt), UTCStamp(conv.UpdatedAt),
	}
	return query, args
}

func (d *aiConversationDialect) RecordActivity(id int64, usage database.AIConversationUsage, at time.Time) (string, []any) {
	query := `UPDATE ai_conversations SET
		message_count = (SELECT COUNT(*) FROM ai_messages WHERE conversation_id = ai_conversations.id),
		total_input_tokens = total_input_tokens + ?, total_output_tokens = total_output_tokens + ?, total_tool_calls = total_tool_calls + ?,
		updated_at = ? WHERE id = ?`
	return query, []any{usage.InputTokens, usage.OutputTokens, usage.ToolCalls, UTCStamp(at), id}
}

func (d *aiConversationDialect) Delete(id int64) (string, []any) {
	return "DELETE FROM ai_conversations WHERE id = ?", []any{id}
}

// DeleteInactiveBefore 最后一次提问早于 before 的对话：先删它们的消息、再删对话（时间都是 RFC 3339 的 UTC，按字符串比即按时间）
func (d *aiConversationDialect) DeleteInactiveBefore() (string, string) {
	return `DELETE FROM ai_messages WHERE conversation_id IN (SELECT id FROM ai_conversations WHERE updated_at < ?)`,
		`DELETE FROM ai_conversations WHERE updated_at < ?`
}

func (d *aiConversationDialect) SelectByID(id int64) (string, []any) {
	return "SELECT id, user_id, cluster_id, title, message_count, total_input_tokens, total_output_tokens, total_tool_calls, created_at, updated_at FROM ai_conversations WHERE id = ?", []any{id}
}

func (d *aiConversationDialect) SelectByUser(userID int64, limit, offset int) (string, []any) {
	return "SELECT id, user_id, cluster_id, title, message_count, total_input_tokens, total_output_tokens, total_tool_calls, created_at, updated_at FROM ai_conversations WHERE user_id = ? ORDER BY updated_at DESC LIMIT ? OFFSET ?",
		[]any{userID, limit, offset}
}

func (d *aiConversationDialect) ScanRow(rows *sql.Rows) (*database.AIConversation, error) {
	conv := &database.AIConversation{}
	var createdAt, updatedAt string
	err := rows.Scan(&conv.ID, &conv.UserID, &conv.ClusterID, &conv.Title, &conv.MessageCount,
		&conv.TotalInputTokens, &conv.TotalOutputTokens, &conv.TotalToolCalls,
		&createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	if t, err := time.Parse(time.RFC3339, createdAt); err == nil {
		conv.CreatedAt = t
	}
	if t, err := time.Parse(time.RFC3339, updatedAt); err == nil {
		conv.UpdatedAt = t
	}
	return conv, nil
}

var _ database.AIConversationDialect = (*aiConversationDialect)(nil)

// ==================== AIMessage Dialect ====================

type AIMessageDialect struct{}

func (d *AIMessageDialect) Insert(msg *database.AIMessage) (string, []any) {
	query := `INSERT INTO ai_messages (conversation_id, role, content, tool_calls, refs,
		view_permission, sensitivity, access_label, withheld_reason, redactions, narrowed, end_reason, history_incomplete, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	args := []any{
		msg.ConversationID, msg.Role, msg.Content, msg.ToolCalls, msg.Refs,
		msg.ViewPermission, msg.Sensitivity, msg.AccessLabel, msg.WithheldReason, msg.Redactions, msg.Narrowed,
		msg.EndReason, msg.HistoryIncomplete, UTCStamp(msg.CreatedAt),
	}
	return query, args
}

func (d *AIMessageDialect) SelectByConversation(convID int64) (string, []any) {
	return `SELECT id, conversation_id, role, content, tool_calls, refs, view_permission, sensitivity, access_label, withheld_reason,
		redactions, narrowed, end_reason, history_incomplete, created_at
		FROM ai_messages WHERE conversation_id = ? ORDER BY created_at ASC, id ASC`, []any{convID}
}

func (d *AIMessageDialect) DeleteByConversation(convID int64) (string, []any) {
	return "DELETE FROM ai_messages WHERE conversation_id = ?", []any{convID}
}

func (d *AIMessageDialect) ScanRow(rows *sql.Rows) (*database.AIMessage, error) {
	msg := &database.AIMessage{}
	var createdAt string
	var toolCalls sql.NullString
	err := rows.Scan(&msg.ID, &msg.ConversationID, &msg.Role, &msg.Content, &toolCalls, &msg.Refs,
		&msg.ViewPermission, &msg.Sensitivity, &msg.AccessLabel, &msg.WithheldReason, &msg.Redactions, &msg.Narrowed,
		&msg.EndReason, &msg.HistoryIncomplete, &createdAt)
	if err != nil {
		return nil, err
	}
	if toolCalls.Valid {
		msg.ToolCalls = toolCalls.String
	}
	if t, err := time.Parse(time.RFC3339, createdAt); err == nil {
		msg.CreatedAt = t
	}
	return msg, nil
}

// ==================== AIProviderModel Dialect ====================

type aiProviderModelDialect struct{}

func (d *aiProviderModelDialect) SelectByProvider(provider string) (string, []any) {
	return selectAIProviderModelColumns + " FROM ai_provider_models WHERE provider = ? ORDER BY sort_order ASC", []any{provider}
}

func (d *aiProviderModelDialect) SelectAll() (string, []any) {
	return selectAIProviderModelColumns + " FROM ai_provider_models ORDER BY provider, sort_order ASC", nil
}

const selectAIProviderModelColumns = "SELECT id, provider, model, display_name, is_default, sort_order, context_window, created_at"

func (d *aiProviderModelDialect) ScanRow(rows *sql.Rows) (*database.AIProviderModel, error) {
	m := &database.AIProviderModel{}
	var createdAt string
	var displayName sql.NullString

	err := rows.Scan(&m.ID, &m.Provider, &m.Model, &displayName, &m.IsDefault, &m.SortOrder, &m.ContextWindow, &createdAt)
	if err != nil {
		return nil, err
	}

	if t, err := time.Parse(time.RFC3339, createdAt); err == nil {
		m.CreatedAt = t
	}
	if displayName.Valid {
		m.DisplayName = displayName.String
	}

	return m, nil
}

var _ database.AIProviderModelDialect = (*aiProviderModelDialect)(nil)
