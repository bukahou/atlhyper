package sqlite

import "testing"

// 第 108 版：已有的库启动时补上 Claude Sonnet 5.6 与 Opus 5.6，排在各自的 5.5 前面；5.5 留着，默认用哪个不变，人改过次序的不动；能退回第 107 版
func TestMigrate_ClaudeModels_ExistingV107Database(t *testing.T) {
	t.Parallel()
	db := openTestDBAt(t, 107)
	if _, err := db.Exec(`INSERT INTO ai_provider_models (provider, model, display_name, is_default, sort_order, context_window, created_at) VALUES
		('anthropic', 'claude-haiku-5-5', 'Claude Haiku 5.5', 1, 1, 1000000, '2026-12-01T00:00:00Z'),
		('anthropic', 'claude-sonnet-5-5', 'Claude Sonnet 5.5', 0, 2, 1000000, '2026-12-01T00:00:00Z'),
		('anthropic', 'claude-opus-5-5', 'Claude Opus 5.5', 0, 3, 1000000, '2026-12-01T00:00:00Z'),
		('anthropic', 'claude-fable-5-2', 'Claude Fable 5.2', 0, 9, 1000000, '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	migrateTo(t, db, 108)
	const order = `SELECT group_concat(model, ' ') FROM (SELECT model FROM ai_provider_models WHERE provider = 'anthropic' ORDER BY sort_order)`
	for range 2 { // 再启动一次也一样
		if err := initDefaultAIModels(db); err != nil {
			t.Fatal(err)
		}
		if got := scalar(t, db, order); got != "claude-haiku-5-5 claude-sonnet-5-6 claude-sonnet-5-5 claude-opus-5-6 claude-opus-5-5 claude-fable-5-2" {
			t.Errorf("补过之后：%s", got)
		}
	}
	if got := scalar(t, db, `SELECT model FROM ai_provider_models WHERE provider = 'anthropic' AND is_default = 1`); got != "claude-haiku-5-5" {
		t.Errorf("默认的：%s", got)
	}
	if got := scalar(t, db, `SELECT group_concat(DISTINCT context_window) FROM ai_provider_models WHERE model IN ('claude-sonnet-5-6', 'claude-opus-5-6')`); got != "1000000" {
		t.Errorf("上下文窗口：%s", got)
	}
	migrateDownTo(t, db, 107)
	if got := scalar(t, db, `SELECT sort_order FROM ai_provider_models WHERE model = 'claude-opus-5-5'`); got != "3" {
		t.Errorf("退回之后：%s", got)
	}
}
