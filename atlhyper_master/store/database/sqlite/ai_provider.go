package sqlite

import (
	"database/sql"
	"encoding/json"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type aiProviderDialect struct{}

func (d *aiProviderDialect) Insert(p *database.AIProvider) (string, []any) {
	query := `INSERT INTO ai_providers (name, key_id, model, description,
		roles, context_window_override,
		total_requests, total_tokens, total_cost, status, created_at, created_by, updated_at, updated_by)
	VALUES (?, ?, ?, ?, ?, ?, 0, 0, 0, 'unknown', ?, ?, ?, ?)`
	args := []any{
		p.Name, p.KeyID, p.Model, p.Description,
		encodeRoles(p.Roles), p.ContextWindowOverride,
		portable.UTCStamp(p.CreatedAt), p.CreatedBy,
		portable.UTCStamp(p.UpdatedAt), p.UpdatedBy,
	}
	return query, args
}

func (d *aiProviderDialect) Update(p *database.AIProvider) (string, []any) {
	query := `UPDATE ai_providers SET name = ?, key_id = ?, model = ?, description = ?, roles = ?, context_window_override = ?, updated_at = ?, updated_by = ? WHERE id = ? AND deleted_at IS NULL`
	return query, []any{p.Name, p.KeyID, p.Model, p.Description, encodeRoles(p.Roles), p.ContextWindowOverride, portable.UTCStamp(p.UpdatedAt), p.UpdatedBy, p.ID}
}

func (d *aiProviderDialect) Delete(id int64) (string, []any) {
	return "UPDATE ai_providers SET deleted_at = ?, key_id = NULL WHERE id = ?", []any{portable.UTCStamp(time.Now()), id}
}

func (d *aiProviderDialect) SelectByID(id int64) (string, []any) {
	return selectAIProviderColumns + ` WHERE p.id = ? AND p.deleted_at IS NULL`, []any{id}
}

func (d *aiProviderDialect) SelectAll() (string, []any) {
	return selectAIProviderColumns + ` WHERE p.deleted_at IS NULL ORDER BY p.id ASC`, nil
}

func (d *aiProviderDialect) MoveKey(from, to int64) (string, []any) {
	return `UPDATE ai_providers SET key_id = ? WHERE key_id = ?`, []any{to, from}
}

func (d *aiProviderDialect) UpdateRoles(id int64, rolesJSON string) (string, []any) {
	return `UPDATE ai_providers SET roles = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`,
		[]any{rolesJSON, portable.UTCStamp(time.Now()), id}
}

// selectAIProviderColumns 厂商、地址与密钥取自它用的那把密钥（ai_keys）；那把不在了时为空
const selectAIProviderColumns = `SELECT p.id, p.name, COALESCE(p.key_id, 0), COALESCE(k.provider, ''), COALESCE(k.api_key, ''), p.model, COALESCE(k.base_url, ''), p.description,
	p.roles, p.context_window_override,
	p.total_requests, p.total_tokens, p.total_cost, p.last_used_at, p.last_error, p.last_error_at,
	p.status, p.status_checked_at, p.created_at, p.created_by, p.updated_at, p.updated_by, p.deleted_at
	FROM ai_providers p LEFT JOIN ai_keys k ON k.id = p.key_id`

func (d *aiProviderDialect) IncrementUsage(id int64, requests, tokens int64, cost float64) (string, []any) {
	return `UPDATE ai_providers SET total_requests = total_requests + ?, total_tokens = total_tokens + ?, total_cost = total_cost + ?, last_used_at = ? WHERE id = ?`,
		[]any{requests, tokens, cost, portable.UTCStamp(time.Now()), id}
}

func (d *aiProviderDialect) UpdateStatus(id int64, status, errorMsg string) (string, []any) {
	now := portable.UTCStamp(time.Now())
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
	var rolesJSON sql.NullString
	var lastUsedAt, lastErrorAt, statusCheckedAt, deletedAt sql.NullString
	var lastError sql.NullString
	var status sql.NullString

	err := rows.Scan(&p.ID, &p.Name, &p.KeyID, &p.Provider, &p.APIKey, &p.Model, &p.BaseURL, &p.Description,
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
	if rolesJSON.Valid && rolesJSON.String != "" {
		p.Roles, _ = listColumn[string](jsonColumn{"ai_providers", p.ID, "roles"}, rolesJSON.String)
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
