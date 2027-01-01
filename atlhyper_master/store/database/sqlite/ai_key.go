package sqlite

import (
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type aiKeyDialect struct{}

const selectAIKeyColumns = `SELECT id, name, provider, base_url, api_key, created_at, created_by, updated_at, updated_by FROM ai_keys`

func (d *aiKeyDialect) Insert(k *database.AIKey) (string, []any) {
	return `INSERT INTO ai_keys (name, provider, base_url, api_key, created_at, created_by, updated_at, updated_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		[]any{k.Name, k.Provider, k.BaseURL, k.APIKey, portable.UTCStamp(k.CreatedAt), k.CreatedBy, portable.UTCStamp(k.UpdatedAt), k.UpdatedBy}
}

func (d *aiKeyDialect) Replace(k *database.AIKey) (string, []any) {
	return `UPDATE ai_keys SET name = ?, provider = ?, base_url = ?, api_key = ?, updated_at = ?, updated_by = ? WHERE id = ?`,
		[]any{k.Name, k.Provider, k.BaseURL, k.APIKey, portable.UTCStamp(k.UpdatedAt), k.UpdatedBy, k.ID}
}

func (d *aiKeyDialect) UpdateKeepingSecret(k, from *database.AIKey) (string, []any) {
	return `UPDATE ai_keys SET name = ?, provider = ?, base_url = ?, updated_at = ?, updated_by = ? WHERE id = ? AND provider = ? AND base_url = ?`,
		[]any{k.Name, k.Provider, k.BaseURL, portable.UTCStamp(k.UpdatedAt), k.UpdatedBy, k.ID, from.Provider, from.BaseURL}
}

func (d *aiKeyDialect) DeleteUnused(id int64) (string, []any) {
	return `DELETE FROM ai_keys WHERE id = ? AND NOT EXISTS (SELECT 1 FROM ai_providers WHERE key_id = ai_keys.id AND deleted_at IS NULL)`, []any{id}
}

func (d *aiKeyDialect) SelectByID(id int64) (string, []any) {
	return selectAIKeyColumns + ` WHERE id = ?`, []any{id}
}

func (d *aiKeyDialect) SelectAll() (string, []any) {
	return selectAIKeyColumns + ` ORDER BY id ASC`, nil
}

func (d *aiKeyDialect) UpdateAPIKey(id int64, sealedAPIKey string) (string, []any) {
	return `UPDATE ai_keys SET api_key = ? WHERE id = ?`, []any{sealedAPIKey, id}
}

func (d *aiKeyDialect) ScanRow(rows *sql.Rows) (*database.AIKey, error) {
	k := &database.AIKey{}
	var createdAt, updatedAt string
	if err := rows.Scan(&k.ID, &k.Name, &k.Provider, &k.BaseURL, &k.APIKey, &createdAt, &k.CreatedBy, &updatedAt, &k.UpdatedBy); err != nil {
		return nil, err
	}
	k.CreatedAt, k.UpdatedAt = portable.ParseStamp(createdAt), portable.ParseStamp(updatedAt)
	return k, nil
}

var _ database.AIKeyDialect = (*aiKeyDialect)(nil)
