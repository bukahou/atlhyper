package sqlite

import "testing"

// 第 105 版：每个模型的厂商、地址、密钥搬进 ai_keys，模型指着自己那一把；软删除的不再有密钥。能退回第 104 版
func TestMigrate_AIKeys_ExistingV104Database(t *testing.T) {
	t.Parallel()
	db := openTestDBAt(t, 104)
	for _, row := range [][]any{
		{"live", "openai", "enc:placeholder-1", "https://api.example.com/v1", nil},
		{"gone", "openai", "", "", "2026-12-01T00:00:00Z"},
		{"keyless", "anthropic", "", nil, nil},
	} {
		if _, err := db.Exec(`INSERT INTO ai_providers (name, provider, api_key, model, base_url, roles, total_tokens, created_at, created_by, updated_at, deleted_at)
			VALUES (?, ?, ?, 'm', ?, '["chat"]', 7, '2026-11-01T00:00:00Z', NULL, '2026-11-02T00:00:00Z', ?)`, row...); err != nil {
			t.Fatal(err)
		}
	}
	migrateTo(t, db, 105)
	joined := `SELECT COALESCE(group_concat(p.name || '|' || k.provider || '|' || k.base_url || '|' || k.api_key || '|' || p.roles || '|' || p.total_tokens, ' '), '')
		FROM ai_providers p JOIN ai_keys k ON k.id = p.key_id`
	const want = `live|openai|https://api.example.com/v1|enc:placeholder-1|["chat"]|7 keyless|anthropic|||["chat"]|7`
	if got := scalar(t, db, joined); got != want {
		t.Errorf("搬过去的：%s", got)
	}
	if n := scalar(t, db, `SELECT COUNT(*) FROM ai_keys`); n != "2" {
		t.Errorf("软删除的不搬：%s 把", n)
	}
	if got := scalar(t, db, `SELECT value FROM settings WHERE key = 'ai_keys.merge_pending'`); got != "true" {
		t.Errorf("应留下还没合过的记号：%q", got)
	}

	migrateDownTo(t, db, 104)
	if got := scalar(t, db, `SELECT group_concat(name || '|' || provider || '|' || base_url || '|' || api_key, ' ') FROM ai_providers WHERE deleted_at IS NULL`); got != `live|openai|https://api.example.com/v1|enc:placeholder-1 keyless|anthropic||` {
		t.Errorf("退回去的：%s", got)
	}

	empty := openTestDBAt(t, 104)
	migrateTo(t, empty, 105)
	if n := scalar(t, empty, `SELECT (SELECT COUNT(*) FROM ai_keys) + (SELECT COUNT(*) FROM settings WHERE key = 'ai_keys.merge_pending')`); n != "0" {
		t.Errorf("没有模型时什么都不留：%s", n)
	}
}
