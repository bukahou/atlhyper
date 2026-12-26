// atlhyper_master_v2/database/sqlite/ai.go
// SQLite AI Dialect 实现 (AIConversation + AIMessage)
package sqlite

import (
	"database/sql"
	"encoding/json"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

// ==================== AIConversation Dialect ====================

type aiConversationDialect struct{}

func (d *aiConversationDialect) Insert(conv *database.AIConversation) (string, []any) {
	query := `INSERT INTO ai_conversations (user_id, cluster_id, title, message_count, total_input_tokens, total_output_tokens, total_tool_calls, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`
	args := []any{
		conv.UserID, conv.ClusterID, conv.Title, conv.MessageCount,
		conv.TotalInputTokens, conv.TotalOutputTokens, conv.TotalToolCalls,
		utcStamp(conv.CreatedAt), utcStamp(conv.UpdatedAt),
	}
	return query, args
}

func (d *aiConversationDialect) RecordActivity(id int64, usage database.AIConversationUsage, at time.Time) (string, []any) {
	query := `UPDATE ai_conversations SET
		message_count = (SELECT COUNT(*) FROM ai_messages WHERE conversation_id = ai_conversations.id),
		total_input_tokens = total_input_tokens + ?, total_output_tokens = total_output_tokens + ?, total_tool_calls = total_tool_calls + ?,
		updated_at = ? WHERE id = ?`
	return query, []any{usage.InputTokens, usage.OutputTokens, usage.ToolCalls, utcStamp(at), id}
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

type aiMessageDialect struct{}

func (d *aiMessageDialect) Insert(msg *database.AIMessage) (string, []any) {
	query := `INSERT INTO ai_messages (conversation_id, role, content, tool_calls, refs,
		view_permission, sensitivity, access_label, withheld_reason, redactions, narrowed, end_reason, history_incomplete, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	args := []any{
		msg.ConversationID, msg.Role, msg.Content, msg.ToolCalls, msg.Refs,
		msg.ViewPermission, msg.Sensitivity, msg.AccessLabel, msg.WithheldReason, msg.Redactions, msg.Narrowed,
		msg.EndReason, msg.HistoryIncomplete, utcStamp(msg.CreatedAt),
	}
	return query, args
}

func (d *aiMessageDialect) SelectByConversation(convID int64) (string, []any) {
	return `SELECT id, conversation_id, role, content, tool_calls, refs, view_permission, sensitivity, access_label, withheld_reason,
		redactions, narrowed, end_reason, history_incomplete, created_at
		FROM ai_messages WHERE conversation_id = ? ORDER BY created_at ASC, id ASC`, []any{convID}
}

// toolResultJSONCleared 清掉原文后的工具结果 JSON：只留调用编号、工具名与是否失败（旧行的键可能是 Go 字段名，两种都认）
const toolResultJSONCleared = `json_object(
		'callId', CASE WHEN json_valid(content) AND json_type(content) = 'object'
			THEN COALESCE(json_extract(content, '$.callId'), json_extract(content, '$.CallID'), '') ELSE '' END,
		'name', CASE WHEN json_valid(content) AND json_type(content) = 'object'
			THEN COALESCE(json_extract(content, '$.name'), json_extract(content, '$.Name'), '') ELSE '' END,
		'content', '',
		'isError', json(CASE WHEN json_valid(content) AND json_type(content) = 'object'
			AND COALESCE(json_extract(content, '$.isError'), json_extract(content, '$.IsError'), 0) THEN 'true' ELSE 'false' END))`

// ClearToolContentBefore 早于 before 的内容档工具结果：清原文（连同图），标「已过保留期」；行保留（工具调用与结果要成对）
func (d *aiMessageDialect) ClearToolContentBefore(before time.Time) (string, []any) {
	return `UPDATE ai_messages SET content = ` + toolResultJSONCleared + `, withheld_reason = 'expired'
		WHERE role = 'tool' AND sensitivity = 'S1' AND withheld_reason = '' AND created_at < ?`, []any{utcStamp(before)}
}

func (d *aiMessageDialect) DeleteByConversation(convID int64) (string, []any) {
	return "DELETE FROM ai_messages WHERE conversation_id = ?", []any{convID}
}

func (d *aiMessageDialect) ScanRow(rows *sql.Rows) (*database.AIMessage, error) {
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

var _ database.AIMessageDialect = (*aiMessageDialect)(nil)

// ==================== AIProvider Dialect ====================

type aiProviderDialect struct{}

func (d *aiProviderDialect) Insert(p *database.AIProvider) (string, []any) {
	query := `INSERT INTO ai_providers (name, provider, api_key, model, base_url, description,
		roles, context_window_override,
		total_requests, total_tokens, total_cost, status, created_at, created_by, updated_at, updated_by)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, 0, 0, 'unknown', ?, ?, ?, ?)`
	rolesJSON := encodeRoles(p.Roles)
	args := []any{
		p.Name, p.Provider, p.APIKey, p.Model, p.BaseURL, p.Description,
		rolesJSON, p.ContextWindowOverride,
		utcStamp(p.CreatedAt), p.CreatedBy,
		utcStamp(p.UpdatedAt), p.UpdatedBy,
	}
	return query, args
}

func (d *aiProviderDialect) Update(p *database.AIProvider) (string, []any) {
	query := `UPDATE ai_providers SET name = ?, provider = ?, api_key = ?, model = ?, base_url = ?, description = ?, roles = ?, context_window_override = ?, updated_at = ?, updated_by = ? WHERE id = ? AND deleted_at IS NULL`
	rolesJSON := encodeRoles(p.Roles)
	args := []any{p.Name, p.Provider, p.APIKey, p.Model, p.BaseURL, p.Description, rolesJSON, p.ContextWindowOverride, utcStamp(p.UpdatedAt), p.UpdatedBy, p.ID}
	return query, args
}

func (d *aiProviderDialect) Delete(id int64) (string, []any) {
	// 软删除，同时清空 API Key：删掉的行没有读取方，密文不留在库里
	return "UPDATE ai_providers SET deleted_at = ?, api_key = '' WHERE id = ?", []any{utcStamp(time.Now()), id}
}

func (d *aiProviderDialect) SelectByID(id int64) (string, []any) {
	return selectAIProviderColumns + ` FROM ai_providers WHERE id = ? AND deleted_at IS NULL`, []any{id}
}

func (d *aiProviderDialect) SelectAll() (string, []any) {
	return selectAIProviderColumns + ` FROM ai_providers WHERE deleted_at IS NULL ORDER BY id ASC`, nil
}

func (d *aiProviderDialect) SelectAllIncludingDeleted() (string, []any) {
	return selectAIProviderColumns + ` FROM ai_providers ORDER BY id ASC`, nil
}

func (d *aiProviderDialect) UpdateRoles(id int64, rolesJSON string) (string, []any) {
	return `UPDATE ai_providers SET roles = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`,
		[]any{rolesJSON, utcStamp(time.Now()), id}
}

const selectAIProviderColumns = `SELECT id, name, provider, api_key, model, base_url, description,
	roles, context_window_override,
	total_requests, total_tokens, total_cost, last_used_at, last_error, last_error_at,
	status, status_checked_at, created_at, created_by, updated_at, updated_by, deleted_at`

func (d *aiProviderDialect) IncrementUsage(id int64, requests, tokens int64, cost float64) (string, []any) {
	return `UPDATE ai_providers SET total_requests = total_requests + ?, total_tokens = total_tokens + ?, total_cost = total_cost + ?, last_used_at = ? WHERE id = ?`,
		[]any{requests, tokens, cost, utcStamp(time.Now()), id}
}

func (d *aiProviderDialect) UpdateAPIKey(id int64, sealedAPIKey string) (string, []any) {
	return `UPDATE ai_providers SET api_key = ? WHERE id = ?`, []any{sealedAPIKey, id}
}

func (d *aiProviderDialect) UpdateStatus(id int64, status, errorMsg string) (string, []any) {
	now := utcStamp(time.Now())
	if errorMsg != "" {
		return `UPDATE ai_providers SET status = ?, last_error = ?, last_error_at = ?, status_checked_at = ? WHERE id = ?`,
			[]any{status, errorMsg, now, now, id}
	}
	// 没有错误说明 = 调用成功：上一次的错误说明与时间一并清掉，否则页面会一直显示旧错误
	return `UPDATE ai_providers SET status = ?, last_error = NULL, last_error_at = NULL, status_checked_at = ? WHERE id = ?`, []any{status, now, id}
}

func (d *aiProviderDialect) ScanRow(rows *sql.Rows) (*database.AIProvider, error) {
	p := &database.AIProvider{}
	var createdAt, updatedAt string
	var baseURL sql.NullString
	var rolesJSON sql.NullString
	var lastUsedAt, lastErrorAt, statusCheckedAt, deletedAt sql.NullString
	var lastError sql.NullString
	var status sql.NullString

	err := rows.Scan(&p.ID, &p.Name, &p.Provider, &p.APIKey, &p.Model, &baseURL, &p.Description,
		&rolesJSON, &p.ContextWindowOverride,
		&p.TotalRequests, &p.TotalTokens, &p.TotalCost, &lastUsedAt, &lastError, &lastErrorAt,
		&status, &statusCheckedAt, &createdAt, &p.CreatedBy, &updatedAt, &p.UpdatedBy, &deletedAt)
	if err != nil {
		return nil, err
	}

	if t, err := time.Parse(time.RFC3339, createdAt); err == nil {
		p.CreatedAt = t
	}
	if t, err := time.Parse(time.RFC3339, updatedAt); err == nil {
		p.UpdatedAt = t
	}
	if baseURL.Valid {
		p.BaseURL = baseURL.String
	}
	if rolesJSON.Valid && rolesJSON.String != "" {
		_ = json.Unmarshal([]byte(rolesJSON.String), &p.Roles)
	}
	if p.Roles == nil {
		p.Roles = []string{}
	}

	if lastUsedAt.Valid {
		if t, err := time.Parse(time.RFC3339, lastUsedAt.String); err == nil {
			p.LastUsedAt = &t
		}
	}
	if lastError.Valid {
		p.LastError = lastError.String
	}
	if lastErrorAt.Valid {
		if t, err := time.Parse(time.RFC3339, lastErrorAt.String); err == nil {
			p.LastErrorAt = &t
		}
	}
	if status.Valid {
		p.Status = status.String
	}
	if statusCheckedAt.Valid {
		if t, err := time.Parse(time.RFC3339, statusCheckedAt.String); err == nil {
			p.StatusCheckedAt = &t
		}
	}
	if deletedAt.Valid {
		if t, err := time.Parse(time.RFC3339, deletedAt.String); err == nil {
			p.DeletedAt = &t
		}
	}

	return p, nil
}

// encodeRoles 将角色列表编码为 JSON 字符串
func encodeRoles(roles []string) string {
	if len(roles) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(roles)
	return string(b)
}

var _ database.AIProviderDialect = (*aiProviderDialect)(nil)

// ==================== AIProviderModel Dialect ====================

type aiProviderModelDialect struct{}

func (d *aiProviderModelDialect) Insert(m *database.AIProviderModel) (string, []any) {
	query := `INSERT INTO ai_provider_models (provider, model, display_name, is_default, sort_order, context_window, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`
	args := []any{m.Provider, m.Model, m.DisplayName, m.IsDefault, m.SortOrder, m.ContextWindow, utcStamp(m.CreatedAt)}
	return query, args
}

func (d *aiProviderModelDialect) Delete(id int64) (string, []any) {
	return "DELETE FROM ai_provider_models WHERE id = ?", []any{id}
}

func (d *aiProviderModelDialect) SelectByID(id int64) (string, []any) {
	return selectAIProviderModelColumns + " FROM ai_provider_models WHERE id = ?", []any{id}
}

func (d *aiProviderModelDialect) SelectByProvider(provider string) (string, []any) {
	return selectAIProviderModelColumns + " FROM ai_provider_models WHERE provider = ? ORDER BY sort_order ASC", []any{provider}
}

func (d *aiProviderModelDialect) SelectAll() (string, []any) {
	return selectAIProviderModelColumns + " FROM ai_provider_models ORDER BY provider, sort_order ASC", nil
}

func (d *aiProviderModelDialect) SelectDefault(provider string) (string, []any) {
	return selectAIProviderModelColumns + " FROM ai_provider_models WHERE provider = ? AND is_default = 1 LIMIT 1", []any{provider}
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
