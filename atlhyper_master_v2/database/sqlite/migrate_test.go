package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"

	"AtlHyper/atlhyper_master_v2/database/sqlite/schema"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "master.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func schemaVersion(t *testing.T, db *sql.DB) int64 {
	t.Helper()
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	v, err := p.GetDBVersion(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func latestVersion(t *testing.T) int64 {
	t.Helper()
	p, err := goose.NewProvider(goose.DialectSQLite3, openTestDB(t), schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	sources := p.ListSources()
	return sources[len(sources)-1].Version
}

func scalar(t *testing.T, db *sql.DB, query string, args ...any) string {
	t.Helper()
	var v sql.NullString
	if err := db.QueryRow(query, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return v.String
}

// 空库：建全部表、版本到最新、种子补齐
func TestMigrate_FreshDatabase(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got, want := schemaVersion(t, db), latestVersion(t); got != want {
		t.Errorf("版本 = %d, want %d", got, want)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM ai_provider_models WHERE provider = 'anthropic' AND model = 'claude-haiku-5-5'"); n != "1" {
		t.Errorf("内置模型目录应包含 claude-haiku-5-5，实际 %s 条", n)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM ai_role_budget"); n != "3" {
		t.Errorf("默认角色预算应有 3 条，实际 %s", n)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM incident_owner_versions"); n != "0" {
		t.Errorf("处理人版本表（第 74 版）应建好且为空，实际 %s", n)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM aiops_incident_recoveries"); n != "0" {
		t.Errorf("服务恢复时刻表（第 75 版）应建好且为空，实际 %s", n)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM action_plans WHERE target_uid = '' AND target_created_at = ''"); n != "0" {
		t.Errorf("方案记对象的两列（第 77 版）应建好，实际 %s", n)
	}
}

// 引入迁移工具之前就存在的库（有表、没有版本表）：不清库，接管为第 1 版后继续迁移
func TestMigrate_AdoptsExistingDatabase(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := context.Background()

	// 造一个「旧库」：只有第 1 版的表结构，没有 goose 的版本表
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DROP TABLE goose_db_version"); err != nil {
		t.Fatal(err)
	}

	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	// 旧数据：东京时区写下的时间、HH:MM 的定时窗口、解析不了的时间、旧模型目录、entrypoint 级 SLO 目标
	mustExec(`INSERT INTO users (username, password_hash, display_name, role, status, created_at, updated_at)
		VALUES ('ops', 'x', 'Ops', 2, 1, '2026-11-19T19:00:00+09:00', '2026-11-19T19:00:00+09:00')`)
	mustExec(`INSERT INTO ai_role_budget (role, schedule_start_time, schedule_end_time, daily_reset_at, updated_at)
		VALUES ('chat', '09:00', '18:00', '2026-11-19T08:30:00+09:00', 'not-a-time')`)
	mustExec(`INSERT INTO ai_provider_models (provider, model, display_name, is_default, sort_order, context_window, created_at)
		VALUES ('anthropic', 'claude-sonnet-4-20250514', 'Claude Sonnet 4', 1, 1, 200000, '2026-11-01T00:00:00Z')`)
	mustExec(`INSERT INTO slo_targets (cluster_id, host, ingress_name, namespace, created_at, updated_at)
		VALUES ('c1', 'web@entrypoint', 'web', 'default', '2026-11-01T00:00:00Z', '2026-11-01T00:00:00Z')`)

	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	if got, want := schemaVersion(t, db), latestVersion(t); got != want {
		t.Errorf("版本 = %d, want %d", got, want)
	}
	if got := scalar(t, db, "SELECT created_at FROM users WHERE username = 'ops'"); got != "2026-11-19T10:00:00Z" {
		t.Errorf("带偏移的时间应换成 UTC，实际 %q", got)
	}
	if got := scalar(t, db, "SELECT daily_reset_at FROM ai_role_budget WHERE role = 'chat'"); got != "2026-11-18T23:30:00Z" {
		t.Errorf("跨日的偏移换算不对，实际 %q", got)
	}
	if got := scalar(t, db, "SELECT schedule_start_time FROM ai_role_budget WHERE role = 'chat'"); got != "09:00" {
		t.Errorf("HH:MM 的定时窗口不应改动，实际 %q", got)
	}
	if got := scalar(t, db, "SELECT updated_at FROM ai_role_budget WHERE role = 'chat'"); got != "not-a-time" {
		t.Errorf("解析不了的值应原样保留，实际 %q", got)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM ai_provider_models WHERE model = 'claude-sonnet-4-20250514'"); n != "0" {
		t.Error("带日期的旧 Claude 模型目录条目应被移除")
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM slo_targets WHERE host LIKE '%@entrypoint%'"); n != "0" {
		t.Error("entrypoint 级的 SLO 目标应被清理")
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM incident_owner_versions"); n != "0" {
		t.Errorf("处理人版本表（第 74 版）应建好且为空，实际 %s", n)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM aiops_incident_recoveries"); n != "0" {
		t.Errorf("服务恢复时刻表（第 75 版）应建好且为空，实际 %s", n)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM action_plans WHERE target_uid = '' AND target_created_at = ''"); n != "0" {
		t.Errorf("方案记对象的两列（第 77 版）应建好，实际 %s", n)
	}
}

// 重复执行：不报错、版本不变、数据不变
func TestMigrate_Idempotent(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	for i := 0; i < 2; i++ {
		if err := migrate(db); err != nil {
			t.Fatalf("第 %d 次 migrate: %v", i+1, err)
		}
	}
	if got, want := schemaVersion(t, db), latestVersion(t); got != want {
		t.Errorf("版本 = %d, want %d", got, want)
	}
}

// 部署器删除后它的两张表不再有读写方：已有库升级时连同旧数据删掉，新库里也没有
func TestMigrate_DropsDeployerTables(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tableExists := func(db *sql.DB, name string) bool {
		return scalar(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?", name) == "1"
	}

	// 上一版本（第 4 版）的已有库：两张表都在，且有数据
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 4); err != nil {
		t.Fatalf("迁到第 4 版: %v", err)
	}
	if _, err := existing.Exec(`INSERT INTO deploy_config (cluster_id, repo_url, created_at, updated_at) VALUES ('c1', 'https://example.com/repo.git', '2026-11-01T00:00:00Z', '2026-11-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := existing.Exec(`INSERT INTO deploy_history (cluster_id, path, namespace, commit_sha, deployed_at) VALUES ('c1', 'apps/x', 'default', 'abc1234', '2026-11-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for _, table := range []string{"deploy_config", "deploy_history"} {
		if tableExists(existing, table) {
			t.Errorf("已有库升级后 %s 应已删除", table)
		}
	}

	// 新库
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for _, table := range []string{"deploy_config", "deploy_history"} {
		if tableExists(fresh, table) {
			t.Errorf("新库里不应有 %s", table)
		}
	}
}

// columnNames 表的全部列名
func columnNames(t *testing.T, db *sql.DB, table string) map[string]bool {
	t.Helper()
	rows, err := db.Query("SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	names := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names[name] = true
	}
	return names
}

// assertServiceAccountSchema 第 6 版的表结构：users 有 kind，api_tokens 及其索引齐全
func assertServiceAccountSchema(t *testing.T, db *sql.DB) {
	t.Helper()
	if !columnNames(t, db, "users")["kind"] {
		t.Error("users 应有 kind 列")
	}
	tokenColumns := columnNames(t, db, "api_tokens")
	for _, column := range []string{"id", "user_id", "name", "token_hash", "token_prefix", "expires_at",
		"last_used_at", "created_by", "created_at", "revoked_at"} {
		if !tokenColumns[column] {
			t.Errorf("api_tokens 缺列 %s", column)
		}
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_api_tokens_user'"); n != "1" {
		t.Error("api_tokens.user_id 上应有索引")
	}
	// 外键指向 users，删账号时令牌一起删
	if got := scalar(t, db, "SELECT \"table\" || ':' || on_delete FROM pragma_foreign_key_list('api_tokens')"); got != "users:CASCADE" {
		t.Errorf("api_tokens 的外键 = %q, want users:CASCADE", got)
	}
}

// 新库：建号不写种类时为 human；种类只能是 human 或 service；令牌哈希唯一
func TestMigrate_ServiceAccounts_FreshDatabase(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	assertServiceAccountSchema(t, db)

	if _, err := db.Exec(`INSERT INTO users (username, password_hash, role, status, created_at, updated_at)
		VALUES ('alice', 'x', 1, 1, '2026-11-26T00:00:00Z', '2026-11-26T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, db, "SELECT kind FROM users WHERE username = 'alice'"); got != "human" {
		t.Errorf("不写种类时 kind = %q, want human", got)
	}
	if _, err := db.Exec(`INSERT INTO users (username, password_hash, kind, created_at, updated_at)
		VALUES ('robot', 'x', 'robot', '2026-11-26T00:00:00Z', '2026-11-26T00:00:00Z')`); err == nil {
		t.Error("kind 只能是 human 或 service")
	}

	insertToken := `INSERT INTO api_tokens (user_id, name, token_hash, token_prefix, created_by, created_at)
		VALUES ((SELECT id FROM users WHERE username = 'alice'), 't', 'same-hash', 'atlp_abc', 'admin', '2026-11-26T00:00:00Z')`
	if _, err := db.Exec(insertToken); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(insertToken); err == nil {
		t.Error("token_hash 应唯一")
	}
}

// 上一版本（第 5 版）的已有库：已有用户都成为 human，数据不变
func TestMigrate_ServiceAccounts_ExistingV5Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 5); err != nil {
		t.Fatalf("迁到第 5 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO users (username, password_hash, display_name, role, status, created_at, updated_at)
		VALUES ('ops', 'x', 'Ops', 3, 1, '2026-11-19T10:00:00Z', '2026-11-19T10:00:00Z')`); err != nil {
		t.Fatal(err)
	}

	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got, want := schemaVersion(t, db), latestVersion(t); got != want {
		t.Errorf("版本 = %d, want %d", got, want)
	}
	assertServiceAccountSchema(t, db)
	if got := scalar(t, db, "SELECT kind || '|' || role || '|' || display_name FROM users WHERE username = 'ops'"); got != "human|3|Ops" {
		t.Errorf("已有用户升级后 = %q, want human|3|Ops", got)
	}
}

// 回退到第 5 版：服务账号连同令牌删除，kind 列去掉，人的账号保留
func TestMigrate_ServiceAccounts_Down(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 6); err != nil {
		t.Fatalf("迁到第 6 版: %v", err)
	}
	for _, row := range []struct{ name, kind string }{{"ops", "human"}, {"haro", "service"}} {
		if _, err := db.Exec(`INSERT INTO users (username, password_hash, kind, created_at, updated_at)
			VALUES (?, 'x', ?, '2026-11-26T00:00:00Z', '2026-11-26T00:00:00Z')`, row.name, row.kind); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := p.DownTo(ctx, 5); err != nil {
		t.Fatalf("回退到第 5 版: %v", err)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'api_tokens'"); n != "0" {
		t.Error("回退后不应再有 api_tokens")
	}
	if columnNames(t, db, "users")["kind"] {
		t.Error("回退后 users 不应再有 kind 列")
	}
	if got := scalar(t, db, "SELECT group_concat(username) FROM users"); got != "ops" {
		t.Errorf("回退后的账号 = %q, want 只剩 ops", got)
	}
}

// 迁移完成后能读出版本（建库时记下、关于页显示），等于编号最大的迁移文件
func TestReadSchemaVersion_IsLatestMigration(t *testing.T) {
	db := openTestDB(t)
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	got, err := readSchemaVersion(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if want := latestVersion(t); got != want {
		t.Errorf("readSchemaVersion = %d, want %d", got, want)
	}
}

// 第 24 版：同一对象同时只能有一个方案在执行 / 观察 / 改回去（数据库兜底并发批准）；在第 23 版、已有方案的库上升级
func TestMigrate_PlanInflightUnique_ExistingV23Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 23); err != nil {
		t.Fatalf("迁到第 23 版: %v", err)
	}
	insert := func(id, status string) error {
		_, err := db.Exec(`INSERT INTO action_plans (id, cluster_id, source, title, change_json, watch_seconds, reversible, status, target_key, created_at, updated_at)
			VALUES (?, 'c1', 'investigation', 't', '{}', 600, 1, ?, 'data/deployment/db', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`, id, status)
		return err
	}
	for id, st := range map[string]string{"p1": "watching", "p2": "proposed", "p3": "failed"} {
		if err := insert(id, st); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got, want := schemaVersion(t, db), latestVersion(t); got != want {
		t.Errorf("版本 = %d, want %d", got, want)
	}
	if err := insert("p4", "proposed"); err != nil {
		t.Errorf("待批准的不受限：%v", err)
	}
	if err := insert("p5", "executing"); !violatesUnique(err) {
		t.Errorf("同一对象第二个进行中的方案应违反唯一约束：%v", err)
	}
}

// 第 25 版：已有的送达记录升级后事件编号与失败类别为空串，新列可写
func TestMigrate_NotifyDeliveryLinks_ExistingV24Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 24); err != nil {
		t.Fatalf("迁到第 24 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO notify_deliveries (batch_id, fingerprint, alert_title, kind, status, attempts, last_error, created_at, updated_at)
		VALUES ('b1', 'incident:x', 't', 'firing', 'failed', 1, '对端返回 500', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	var incidentID, errorKind string
	if err := db.QueryRow(`SELECT incident_id, error_kind FROM notify_deliveries WHERE batch_id = 'b1'`).Scan(&incidentID, &errorKind); err != nil {
		t.Fatal(err)
	}
	if incidentID != "" || errorKind != "" {
		t.Errorf("旧行应为空串：%q %q", incidentID, errorKind)
	}
	if _, err := db.Exec(`UPDATE notify_deliveries SET incident_id = 'x', error_kind = 'rejected' WHERE batch_id = 'b1'`); err != nil {
		t.Errorf("新列应可写：%v", err)
	}
}

// 第 26 版：已有的审计记录升级后对象为空串
func TestMigrate_AuditTarget_ExistingV25Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 25); err != nil {
		t.Fatalf("迁到第 25 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO audit_logs (timestamp, action, resource, method, path, status_code, success)
		VALUES ('2026-12-01T00:00:00Z', 'read', 'secret', 'POST', '/api/v2/ops/secrets/data', 200, 1)`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	var target string
	if err := db.QueryRow(`SELECT target FROM audit_logs`).Scan(&target); err != nil || target != "" {
		t.Errorf("旧行的对象应为空串：%q %v", target, err)
	}
}

// 第 27 版：已有的库升级后有刷新进度表，可写可读
func TestMigrate_ErrorGroupProgress_ExistingV26Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 26); err != nil {
		t.Fatalf("迁到第 26 版: %v", err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO error_group_progress (cluster_id, refreshed_until) VALUES ('c1', '2026-12-01T00:00:00Z')`); err != nil {
		t.Errorf("新表应可写：%v", err)
	}
}

// 第 29 版删掉 ai_settings：上一版本的已有库（表里有一行）升级后表不在，新库里也没有
func TestMigrate_DropsAISettings(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tableExists := func(db *sql.DB) bool {
		return scalar(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'ai_settings'") == "1"
	}
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 28); err != nil {
		t.Fatalf("迁到第 28 版: %v", err)
	}
	if _, err := existing.Exec(`INSERT INTO ai_settings (id, tool_timeout, updated_at) VALUES (1, 30, '2026-11-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if tableExists(existing) {
		t.Error("已有库升级后 ai_settings 应已删除")
	}
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if tableExists(fresh) {
		t.Error("新库里不应有 ai_settings")
	}
}

// 第 31 版：链路服务名与 Deployment 的对应表。空库与第 30 版的已有库（带别的数据）升级后都能写能读，已有数据不动
func TestMigrate_TracedServiceWorkloads(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 30); err != nil {
		t.Fatalf("迁到第 30 版: %v", err)
	}
	if _, err := existing.Exec(`INSERT INTO alert_condition_progress (condition_id, cluster_id, phase, evaluated_at)
		VALUES ('cond-1', 'c1', 'breach', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 30 版升级: %v", err)
	}
	if n := scalar(t, existing, `SELECT COUNT(*) FROM alert_condition_progress`); n != "1" {
		t.Errorf("已有数据应还在，实际 %s 行", n)
	}
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	for name, db := range map[string]*sql.DB{"第 30 版的已有库": existing, "空库": fresh} {
		insert := `INSERT INTO traced_service_workloads (cluster_id, namespace, service, deployment, last_seen, confirmed_at)
			VALUES ('c1', 'shop', 'gateway-dev', 'gateway', '2026-12-04T00:00:00Z', '2026-12-04T01:00:00Z')`
		if _, err := db.Exec(insert); err != nil {
			t.Errorf("%s：新表应可写：%v", name, err)
			continue
		}
		if _, err := db.Exec(insert); err == nil {
			t.Errorf("%s：同一集群、命名空间、服务名只能有一行", name)
		}
		if got := scalar(t, db, `SELECT deployment FROM traced_service_workloads WHERE cluster_id = 'c1' AND namespace = 'shop' AND service = 'gateway-dev'`); got != "gateway" {
			t.Errorf("%s：读回 %q", name, got)
		}
	}
}

// 第 32 版：分析报告记下谁发起、带了什么说明。第 31 版的已有库（有一份旧报告）升级后旧报告两项为空串，新旧库都能写能读
func TestMigrate_AIReportRequester(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 31); err != nil {
		t.Fatalf("迁到第 31 版: %v", err)
	}
	if _, err := existing.Exec(`INSERT INTO ai_reports (incident_id, cluster_id, role, trigger, created_at) VALUES ('inc-1', 'c1', 'analysis', 'manual', '2026-12-04T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 31 版升级: %v", err)
	}
	if got := scalar(t, existing, `SELECT requested_by || '|' || note FROM ai_reports WHERE incident_id = 'inc-1'`); got != "|" {
		t.Errorf("旧报告两项应为空串：%q", got)
	}
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	for name, db := range map[string]*sql.DB{"第 31 版的已有库": existing, "空库": fresh} {
		if _, err := db.Exec(`INSERT INTO ai_reports (incident_id, cluster_id, role, trigger, requested_by, note, created_at)
			VALUES ('inc-2', 'c1', 'analysis', 'manual', 'alice', '这是测试对象', '2026-12-04T01:00:00Z')`); err != nil {
			t.Errorf("%s：写不进：%v", name, err)
			continue
		}
		if got := scalar(t, db, `SELECT requested_by || '|' || note FROM ai_reports WHERE incident_id = 'inc-2'`); got != "alice|这是测试对象" {
			t.Errorf("%s：读回 %q", name, got)
		}
	}
}

// 第 33 版：方案记下条件的说明（为什么这次不判服务指标）。第 32 版的已有库（有一个方案）升级后为空串，新旧库都能写能读
func TestMigrate_ActionPlanCriteriaNote(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 32); err != nil {
		t.Fatalf("迁到第 32 版: %v", err)
	}
	insert := `INSERT INTO action_plans (id, cluster_id, source, title, change_json, watch_seconds, reversible, status, target_key, created_at, updated_at)
		VALUES (?, 'c1', 'investigation', 't', '{}', 600, 1, 'proposed', 'data/deployment/db', '2026-12-04T00:00:00Z', '2026-12-04T00:00:00Z')`
	if _, err := existing.Exec(insert, "plan-old"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 32 版升级: %v", err)
	}
	if got := scalar(t, existing, `SELECT criteria_note FROM action_plans WHERE id = 'plan-old'`); got != "" {
		t.Errorf("旧方案应为空串：%q", got)
	}
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	for name, db := range map[string]*sql.DB{"第 32 版的已有库": existing, "空库": fresh} {
		if _, err := db.Exec(insert, "plan-new"); err != nil {
			t.Fatalf("%s：%v", name, err)
		}
		if _, err := db.Exec(`UPDATE action_plans SET criteria_note = 'baseline_cold' WHERE id = 'plan-new'`); err != nil {
			t.Errorf("%s：写不进：%v", name, err)
		}
	}
}

// 改版前执行过的方案：批准、执行完成与结果补进挂的事件的时间线（与方案模块写的同一种类型与详情）；不挂事件的、滚动完成那一步、作废与只要方案的不补
func TestMigrate_PlanStepsIntoIncidentTimeline(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 33); err != nil {
		t.Fatalf("迁到第 33 版: %v", err)
	}
	stmts := []string{
		`INSERT INTO aiops_incidents (id, cluster_id, state, severity, subject, root_cause, peak_risk, started_at, created_at, source)
			VALUES ('inc-1', 'c1', 'recovery', 'critical', 'ns/deployment/web', 'ns/pod/web-a', 0.9, '2026-12-04T11:39:42Z', '2026-12-04T11:41:42Z', 'detected')`,
		`INSERT INTO action_plans (id, cluster_id, incident_id, source, title, change_json, watch_seconds, reversible, status, target_key, created_at, updated_at, approved_by, approved_at)
			VALUES ('plan-1', 'c1', 'inc-1', 'investigation', '调大内存', '{"kind":"set_resources"}', 600, 1, 'succeeded', 'ns/deployment/web', '2026-12-04T14:31:00Z', '2026-12-04T14:42:51Z', 'bukahou', '2026-12-04T14:32:50Z')`,
		`INSERT INTO action_plans (id, cluster_id, incident_id, source, title, change_json, watch_seconds, reversible, status, target_key, created_at, updated_at)
			VALUES ('plan-2', 'c1', '', 'capacity', '容量', '{"kind":"set_resources"}', 600, 1, 'succeeded', 'ns/deployment/web', '2026-12-04T14:31:00Z', '2026-12-04T14:42:51Z')`,
		`INSERT INTO action_plan_steps (plan_id, seq, at, status, actor, code) VALUES
			('plan-1', 1, '2026-12-04T14:31:00Z', 'proposed', 'atlhyper', ''),
			('plan-1', 2, '2026-12-04T14:32:50Z', 'executing', 'bukahou', ''),
			('plan-1', 3, '2026-12-04T14:32:51Z', 'watching', 'atlhyper', ''),
			('plan-1', 4, '2026-12-04T14:33:20Z', 'watching', 'atlhyper', 'rollout_done'),
			('plan-1', 5, '2026-12-04T14:42:51Z', 'succeeded', 'atlhyper', 'criteria_met'),
			('plan-2', 1, '2026-12-04T14:31:00Z', 'proposed', 'alice', ''),
			('plan-2', 2, '2026-12-04T14:32:50Z', 'executing', 'alice', '')`,
	}
	for _, s := range stmts {
		if _, err := existing.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 33 版升级: %v", err)
	}
	rows, err := existing.Query(`SELECT timestamp, event_type, entity_key, json_extract(detail, '$.planId'), json_extract(detail, '$.change'), json_extract(detail, '$.actor'), json_extract(detail, '$.code')
		FROM aiops_incident_timeline WHERE incident_id = 'inc-1' ORDER BY timestamp, id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var at, kind, entity, plan, change, actor, code string
		if err := rows.Scan(&at, &kind, &entity, &plan, &change, &actor, &code); err != nil {
			t.Fatal(err)
		}
		got = append(got, strings.Join([]string{at, kind, entity, plan, change, actor, code}, "|"))
	}
	want := []string{
		"2026-12-04T14:32:50Z|plan_approved|ns/deployment/web|plan-1|set_resources|bukahou|",
		"2026-12-04T14:32:51Z|plan_executed|ns/deployment/web|plan-1|set_resources||",
		"2026-12-04T14:42:51Z|plan_succeeded|ns/deployment/web|plan-1|set_resources||criteria_met",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("补进时间线：\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if n := scalar(t, existing, `SELECT COUNT(*) FROM aiops_incident_timeline`); n != "3" {
		t.Errorf("不挂事件的不补：%s 条", n)
	}
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
}

// 第 35 版：清掉服务 P99 的基线（此前每轮都学，请求很少的窗口里只有极快的健康检查，平时的范围被压到远低于真实请求），
// 让它按「请求够数的窗口才学」重新学；同一服务的其他指标、别的实体不动。第 34 版的已有库升级，空库照常
func TestMigrate_ClearsServiceP99Baselines(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 34); err != nil {
		t.Fatalf("迁到第 34 版: %v", err)
	}
	if _, err := existing.Exec(`INSERT INTO aiops_baseline_states (cluster_id, entity_key, metric_name, ema, variance, count, updated_at) VALUES
		('c1', 'web/service/gw', 'apm_p99_latency', 0.25, 0.001, 742, 1764896000),
		('c2', 'api/service/orders', 'apm_p99_latency', 180, 400, 90000, 1764896000),
		('c1', 'web/service/gw', 'apm_error_rate', 0, 0, 742, 1764896000),
		('c1', 'web/service/gw', 'apm_rps', 0.002, 0, 742, 1764896000),
		('c1', '_cluster/node/n1', 'cpu_usage', 30, 4, 900, 1764896000)`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 34 版升级: %v", err)
	}
	if n := scalar(t, existing, `SELECT COUNT(*) FROM aiops_baseline_states WHERE metric_name = 'apm_p99_latency'`); n != "0" {
		t.Errorf("服务 P99 的基线应全部清掉，还剩 %s 条", n)
	}
	if got := scalar(t, existing, `SELECT group_concat(entity_key || ':' || metric_name, ',') FROM (SELECT entity_key, metric_name FROM aiops_baseline_states ORDER BY entity_key, metric_name)`); got != "_cluster/node/n1:cpu_usage,web/service/gw:apm_error_rate,web/service/gw:apm_rps" {
		t.Errorf("其他指标不动：%s", got)
	}
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
}

// 第 36 版：事件与判断进度记下开立它的自带检测（哪一项、哪个域名）；还在持续的探测告警就地结束（不发恢复通知），别的告警不动。
// 第 35 版的已有库升级后旧行两列为空串，新旧库都能写能读
func TestMigrate_IncidentDetector(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 35); err != nil {
		t.Fatalf("迁到第 35 版: %v", err)
	}
	stmts := []string{
		`INSERT INTO aiops_incidents (id, cluster_id, state, severity, subject, root_cause, peak_risk, started_at, created_at, source)
			VALUES ('inc-old', 'c1', 'incident', 'high', 'ns/deployment/web', 'ns/pod/web-a', 0.7, '2026-12-04T11:39:42Z', '2026-12-04T11:41:42Z', 'detected')`,
		`INSERT INTO alert_condition_progress (condition_id, cluster_id, phase, evaluated_at) VALUES ('cond-1', 'c1', 'idle', '2026-12-04T11:39:42Z')`,
		`INSERT INTO alerts (fingerprint, source, cluster_id, severity, status, kind, starts_at, updated_at) VALUES
			('probe:c1:shop.example.com:unreachable', 'probe', 'c1', 'critical', 'firing', 'firing', '2026-12-04T11:00:00Z', '2026-12-04T11:00:00Z'),
			('probe:c1:shop.example.com:cert_expiring', 'probe', 'c1', 'medium', 'resolved', 'resolved', '2026-12-03T11:00:00Z', '2026-12-03T12:00:00Z'),
			('incident:inc-old', 'incident', 'c1', 'high', 'firing', 'firing', '2026-12-04T11:41:42Z', '2026-12-04T11:41:42Z')`,
	}
	for _, s := range stmts {
		if _, err := existing.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 35 版升级: %v", err)
	}
	if got := scalar(t, existing, `SELECT detector_key || '|' || detector_target FROM aiops_incidents WHERE id = 'inc-old'`); got != "|" {
		t.Errorf("旧事件两列应为空串：%q", got)
	}
	if got := scalar(t, existing, `SELECT detector_key || '|' || detector_target FROM alert_condition_progress WHERE condition_id = 'cond-1'`); got != "|" {
		t.Errorf("旧进度两列应为空串：%q", got)
	}
	if got := scalar(t, existing, `SELECT status || '|' || kind || '|' || (ends_at IS NOT NULL) FROM alerts WHERE fingerprint = 'probe:c1:shop.example.com:unreachable'`); got != "resolved|resolved|1" {
		t.Errorf("持续中的探测告警应结束：%q", got)
	}
	if got := scalar(t, existing, `SELECT status FROM alerts WHERE fingerprint = 'incident:inc-old'`); got != "firing" {
		t.Errorf("别的告警不动：%q", got)
	}
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	for name, db := range map[string]*sql.DB{"第 35 版的已有库": existing, "空库": fresh} {
		if _, err := db.Exec(`INSERT INTO aiops_incidents (id, cluster_id, state, severity, subject, root_cause, peak_risk, started_at, created_at, source, detector_key, detector_target)
			VALUES ('inc-new', 'c1', 'warning', 'critical', 'shop/ingress/web', 'shop/ingress/web', 0.9, '2026-12-05T00:00:00Z', '2026-12-05T00:00:00Z', 'detector', 'probe_unreachable', 'shop.example.com')`); err != nil {
			t.Errorf("%s：事件写不进：%v", name, err)
			continue
		}
		if _, err := db.Exec(`INSERT INTO alert_condition_progress (condition_id, cluster_id, phase, evaluated_at, detector_key, detector_target)
			VALUES ('detector:probe_unreachable:c1:shop.example.com', 'c1', 'firing', '2026-12-05T00:00:00Z', 'probe_unreachable', 'shop.example.com')`); err != nil {
			t.Errorf("%s：进度写不进：%v", name, err)
			continue
		}
		if got := scalar(t, db, `SELECT detector_key || '|' || detector_target FROM aiops_incidents WHERE id = 'inc-new'`); got != "probe_unreachable|shop.example.com" {
			t.Errorf("%s：事件读回 %q", name, got)
		}
	}
}

// 第 37 版：方案记下规则建的理由（reason_json），剖析按要求者查有索引。第 36 版的已有库升级后旧方案为空串，新旧库都能写能读
func TestMigrate_PlanReasonProfileRequester(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 36); err != nil {
		t.Fatalf("迁到第 36 版: %v", err)
	}
	insert := `INSERT INTO action_plans (id, cluster_id, source, title, change_json, watch_seconds, reversible, status, target_key, created_at, updated_at)
		VALUES (?, 'c1', 'investigation', 't', '{}', 600, 1, 'proposed', 'data/deployment/db', '2026-12-05T00:00:00Z', '2026-12-05T00:00:00Z')`
	if _, err := existing.Exec(insert, "plan-old"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 36 版升级: %v", err)
	}
	if got := scalar(t, existing, `SELECT reason_json FROM action_plans WHERE id = 'plan-old'`); got != "" {
		t.Errorf("旧方案应为空串：%q", got)
	}
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	for name, db := range map[string]*sql.DB{"第 36 版的已有库": existing, "空库": fresh} {
		if _, err := db.Exec(insert, "plan-new"); err != nil {
			t.Fatalf("%s：%v", name, err)
		}
		if _, err := db.Exec(`UPDATE action_plans SET reason_json = '{"code":"plan.reason.slow_cpu_low"}' WHERE id = 'plan-new'`); err != nil {
			t.Errorf("%s：写不进：%v", name, err)
		}
		if got := scalar(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_profiles_requested_by'`); got != "1" {
			t.Errorf("%s：没有要求者索引", name)
		}
	}
}

// 第 44 版：已有的设置修改按请求体补上集群；告警条件的删除按同一条件更早的记录补；请求体不是 JSON 的不报错、留空
func TestMigrate_AuditCluster_ExistingV43Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 43); err != nil {
		t.Fatalf("迁到第 43 版: %v", err)
	}
	rows := []struct{ ts, resource, action, body, target string }{
		{"2026-12-01T00:00:00Z", "probe_target", "update", `{"clusterId":"c1","path":"/x"}`, `{"kind":"probe_target","namespace":"","name":"a.example.com"}`},
		{"2026-12-01T00:01:00Z", "alert_condition", "create", `{"clusterId":"c2","name":"n"}`, `{"kind":"alert_condition","namespace":"","name":"cond-1"}`},
		{"2026-12-01T00:02:00Z", "alert_condition", "delete", ``, `{"kind":"alert_condition","namespace":"","name":"cond-1"}`},
		{"2026-12-01T00:03:00Z", "probe_target", "update", `[请求体过大，未记录内容]`, `not json`},
		{"2026-12-01T00:04:00Z", "user", "update", `{"clusterId":"c1"}`, ``},
	}
	for _, r := range rows {
		if _, err := db.Exec(`INSERT INTO audit_logs (timestamp, user_id, username, role, source, action, resource, method, path, request_body, status_code, success, error_message, ip, user_agent, duration_ms, command_id, target)
			VALUES (?, 1, 'u', 3, 'web', ?, ?, 'PUT', '/p', ?, 200, 1, '', '', '', 1, '', ?)`, r.ts, r.action, r.resource, r.body, r.target); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	got := []string{}
	res, err := db.Query(`SELECT cluster_id FROM audit_logs ORDER BY timestamp`)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Close()
	for res.Next() {
		var c string
		_ = res.Scan(&c)
		got = append(got, c)
	}
	if want := "c1,c2,c2,,"; strings.Join(got, ",") != want {
		t.Errorf("集群 %q，期望 %q", strings.Join(got, ","), want)
	}
	var origin string
	if _, err := db.Exec(`INSERT INTO change_events (id, cluster_id, at, kind, entity_key, detail, actor, source) VALUES ('e', 'c1', '2026-12-01T00:00:00Z', 'rollout', 'a/deployment/b', '{}', '', 'k8s')`); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT origin FROM change_events WHERE id = 'e'`).Scan(&origin); err != nil || origin != "" {
		t.Errorf("已有的变更来源为空串：%q %v", origin, err)
	}
}

// 第 46 版：送达记录存发出去的消息；已有的行升级后为空串（没有存正文）
func TestMigrate_NotifyDeliveryMessage_ExistingV45Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 45); err != nil {
		t.Fatalf("迁到第 45 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO notify_deliveries (batch_id, fingerprint, alert_title, kind, status, attempts, last_error, created_at, updated_at)
		VALUES ('b1', 'incident:x', 't', 'firing', 'success', 1, '', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got := scalar(t, db, `SELECT message_subject || '|' || message_body || '|' || message_format FROM notify_deliveries WHERE batch_id = 'b1'`); got != "||" {
		t.Errorf("旧行应为空串：%q", got)
	}
}

// 第 47 版：错误种类记下分法版本；已有的行升级后为 0（按旧分法记的），之后按新版本再出现时更新上来
func TestMigrate_ErrorGroupScheme_ExistingV46Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 46); err != nil {
		t.Fatalf("迁到第 46 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO error_groups (cluster_id, fingerprint, service, namespace, error_type, operation, first_seen, last_seen)
		VALUES ('c1', '0123456789abcdef', 'gateway', 'shop', '', 'HTTP POST', '2026-12-01T00:00:00Z', '2026-12-01T00:01:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got := scalar(t, db, `SELECT scheme FROM error_groups WHERE fingerprint = '0123456789abcdef'`); got != "0" {
		t.Errorf("旧行的分法版本应为 0：%q", got)
	}
}

// 第 48 版：作业跑完的旧记录（来源记成认不出或没记）改成 none —— 作业的开始与结束不写「谁改的」
func TestMigrate_JobRunOrigin_ExistingV47Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 47); err != nil {
		t.Fatalf("迁到第 47 版: %v", err)
	}
	for _, row := range []struct{ id, kind, origin string }{{"a", "job_finished", "unknown"}, {"b", "job_finished", ""}, {"c", "rollout", "unknown"}, {"d", "job_finished", "manual"}} {
		if _, err := db.Exec(`INSERT INTO change_events (id, cluster_id, at, kind, entity_key, source, origin) VALUES (?, 'c1', '2026-12-01T00:00:00Z', ?, 'shop/job/x', 'k8s', ?)`, row.id, row.kind, row.origin); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for id, want := range map[string]string{"a": "none", "b": "none", "c": "unknown", "d": "manual"} {
		if got := scalar(t, db, `SELECT origin FROM change_events WHERE id = '`+id+`'`); got != want {
			t.Errorf("%s 的来源应为 %q：%q", id, want, got)
		}
	}
}

// 第 49 版：网页登录的会话与刷新令牌两张表；已有的库（第 48 版，有用户）升级后表在、外键随用户删除生效
func TestMigrate_AuthSessions_ExistingV48Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 48); err != nil {
		t.Fatalf("迁到第 48 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO users (id, username, password_hash, display_name, email, role, status, created_at, updated_at)
		VALUES (5, 'u', 'placeholder-not-a-real-hash', '', '', 1, 1, '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for table, want := range map[string]string{"auth_sessions": "users:CASCADE", "auth_refresh_tokens": "auth_sessions:CASCADE"} {
		if got := scalar(t, db, `SELECT "table" || ':' || on_delete FROM pragma_foreign_key_list('`+table+`')`); got != want {
			t.Errorf("%s 的外键 %q，期望 %q", table, got, want)
		}
	}
	if _, err := db.Exec(`INSERT INTO auth_sessions (id, user_id, method, created_at, last_used_at, idle_expires_at, expires_at) VALUES ('s1', 5, 'password', 'a', 'a', 'b', 'c')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO auth_sessions (id, user_id, method, created_at, last_used_at, idle_expires_at, expires_at) VALUES ('s2', 5, 'cookie', 'a', 'a', 'b', 'c')`); err == nil {
		t.Error("登录方式只认 password / oidc")
	}
}

// 第 50 版：记来源之前的变更（origin 为空串）按当时就有的依据补上来源 —— 与现在列表的显示、筛选是同一套判法：
// HPA 调的扩缩容 → hpa，定时任务起 Job → schedule，Job 跑完 → none，其余 → unknown；已有来源的不动；详情不是 JSON 的也不出错
func TestMigrate_ChangeLegacyOrigin_ExistingV49Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 49); err != nil {
		t.Fatalf("迁到第 49 版: %v", err)
	}
	rows := []struct{ id, kind, detail, origin, want string }{
		{"a", "scale", `{"replicas":{"from":1,"to":2},"scaledBy":"hpa"}`, "", "hpa"},
		{"b", "scale", `{"replicas":{"from":1,"to":2},"scaledBy":"manual"}`, "", "unknown"},
		{"c", "cronjob_started", `{"job":"x-1"}`, "", "schedule"},
		{"d", "job_finished", `{"result":"succeeded"}`, "", "none"},
		{"e", "rollout", `{}`, "", "unknown"},
		{"f", "scale", `not json`, "", "unknown"},
		{"g", "rollout", `{}`, "argocd", "argocd"},
		{"h", "cronjob_started", `{}`, "manual", "manual"},
	}
	for _, r := range rows {
		if _, err := db.Exec(`INSERT INTO change_events (id, cluster_id, at, kind, entity_key, detail, source, origin) VALUES (?, 'c1', '2026-12-01T00:00:00Z', ?, 'shop/x/y', ?, 'k8s', ?)`, r.id, r.kind, r.detail, r.origin); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for _, r := range rows {
		if got := scalar(t, db, `SELECT origin FROM change_events WHERE id = ?`, r.id); got != r.want {
			t.Errorf("%s（%s）的来源 %q，期望 %q", r.id, r.kind, got, r.want)
		}
	}
	if n := scalar(t, db, `SELECT COUNT(*) FROM change_events WHERE origin = ''`); n != "0" {
		t.Errorf("不该再有空的来源：%s 条", n)
	}
}

// 第 51 版：错误种类记下状态码与方法；已有的行为 0 / 空串
func TestMigrate_ErrorGroupStatus_ExistingV50Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 50); err != nil {
		t.Fatalf("迁到第 50 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO error_groups (cluster_id, fingerprint, service, namespace, error_type, operation, first_seen, last_seen)
		VALUES ('c1', '0123456789abcdef', 'gateway', 'shop', '', 'HTTP POST', '2026-12-01T00:00:00Z', '2026-12-01T00:01:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got := scalar(t, db, `SELECT status_code || '|' || method FROM error_groups WHERE fingerprint = '0123456789abcdef'`); got != "0|" {
		t.Errorf("旧行的状态码与方法应为 0 与空串：%q", got)
	}
}

// 第 52 版：已有的调查报告升级后「调查时的严重度与成员数」为空串与 0（不知道），新报告能写能读
func TestMigrate_AIReportIncidentShape_ExistingV51Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 51); err != nil {
		t.Fatalf("迁到第 51 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO ai_reports (incident_id, cluster_id, role, trigger, created_at) VALUES ('inc-1', 'c1', 'background', 'state_escalated', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got := scalar(t, db, `SELECT incident_severity || '|' || incident_members FROM ai_reports WHERE incident_id = 'inc-1'`); got != "|0" {
		t.Errorf("旧报告应为空串与 0：%q", got)
	}
	if _, err := db.Exec(`UPDATE ai_reports SET incident_severity = 'high', incident_members = 3 WHERE incident_id = 'inc-1'`); err != nil {
		t.Errorf("新列应可写：%v", err)
	}
}

// 第 53 版：已有的策略行取反复合并的出厂值，已有的告警次数为 0、三个时刻为空
func TestMigrate_NotifyReoccur_ExistingV52Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 52); err != nil {
		t.Fatalf("迁到第 52 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO notify_policy (id, updated_at) VALUES (1, '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO alerts (fingerprint, source, cluster_id, severity, status, kind, title, starts_at, updated_at)
		VALUES ('incident:x', 'incident', 'c1', 'high', 'resolved', 'resolved', 't', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got := scalar(t, db, `SELECT reoccur_window_seconds || '|' || reoccur_settle_seconds || '|' || reoccur_notice_interval_seconds FROM notify_policy WHERE id = 1`); got != "3600|1800|1800" {
		t.Errorf("已有的策略取出厂值：%q", got)
	}
	if got := scalar(t, db, `SELECT reoccurrences || '|' || COALESCE(reoccur_notified_at, '') || COALESCE(resolve_held_until, '') || COALESCE(settled_at, '') FROM alerts WHERE fingerprint = 'incident:x'`); got != "0|" {
		t.Errorf("已有的告警：%q", got)
	}
}

// 第 54 版：送达记录加「这一轮反复的第几次」，已有的记录为 0（读出来是「没有这个数」）；空库也迁得上去
func TestMigrate_DeliveryReoccurrences_ExistingV53Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 53); err != nil {
		t.Fatalf("迁到第 53 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO notify_deliveries (batch_id, fingerprint, alert_title, kind, status, created_at, updated_at)
		VALUES ('b-1', 'incident:x', 't', 'reoccurring', 'success', '2026-12-07T00:00:00Z', '2026-12-07T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got := scalar(t, db, `SELECT reoccurrences FROM notify_deliveries WHERE batch_id = 'b-1'`); got != "0" {
		t.Errorf("已有的送达记录：%q", got)
	}

	empty := openTestDB(t)
	if err := migrate(empty); err != nil {
		t.Fatalf("空库: %v", err)
	}
	if _, err := empty.Exec(`INSERT INTO notify_deliveries (batch_id, fingerprint, alert_title, kind, status, reoccurrences, created_at, updated_at)
		VALUES ('b-2', 'incident:y', 't', 'reoccurring', 'success', 4, '2026-12-07T00:00:00Z', '2026-12-07T00:00:00Z')`); err != nil {
		t.Errorf("新列应可写：%v", err)
	}
}

// 第 54 版的库迁上来：已有的事件没有前一起（空串）；空库迁到最新后新列可写、可按它反查后一起
func TestMigrate_IncidentPrevious_ExistingV54Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 54); err != nil {
		t.Fatalf("迁到第 54 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO aiops_incidents (id, cluster_id, state, severity, subject, root_cause, peak_risk, started_at, created_at, source)
		VALUES ('inc-old', 'c1', 'recovery', 'high', 'shop/ingress/web', '', 0.7, '2026-12-07T07:03:00Z', '2026-12-07T07:03:00Z', 'detector')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got := scalar(t, db, `SELECT previous_incident_id FROM aiops_incidents WHERE id = 'inc-old'`); got != "" {
		t.Errorf("已有的事件：%q", got)
	}

	empty := openTestDB(t)
	if err := migrate(empty); err != nil {
		t.Fatalf("空库: %v", err)
	}
	if _, err := empty.Exec(`INSERT INTO aiops_incidents (id, cluster_id, state, severity, subject, root_cause, peak_risk, started_at, created_at, source, previous_incident_id)
		VALUES ('inc-new', 'c1', 'warning', 'high', 'shop/ingress/web', '', 0.7, '2026-12-07T11:11:00Z', '2026-12-07T11:11:00Z', 'detector', 'inc-old')`); err != nil {
		t.Fatalf("新列应可写：%v", err)
	}
	if got := scalar(t, empty, `SELECT id FROM aiops_incidents WHERE previous_incident_id = 'inc-old'`); got != "inc-new" {
		t.Errorf("按前一起反查：%q", got)
	}
}

// 第 56 版：入口路径上的共用组件（按集群的一张清单）；在第 55 版的已有库上升级，空库直接建
func TestMigrate_EntryComponents_ExistingV55Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 55); err != nil {
		t.Fatalf("迁到第 55 版: %v", err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for _, d := range []*sql.DB{db, func() *sql.DB {
		empty := openTestDB(t)
		if err := migrate(empty); err != nil {
			t.Fatalf("空库: %v", err)
		}
		return empty
	}()} {
		ins := `INSERT INTO cluster_entry_components (cluster_id, namespace, kind, name, note, created_by, created_at)
			VALUES ('c1', 'edge', 'Deployment', 'tunnel', '', 'alice', '2026-12-07T10:00:00Z')`
		if _, err := d.Exec(ins); err != nil {
			t.Fatalf("新表应可写：%v", err)
		}
		if _, err := d.Exec(ins); err == nil {
			t.Error("同一集群的同一项应被唯一约束挡住")
		}
		if got := scalar(t, d, `SELECT COUNT(*) FROM cluster_entry_components WHERE cluster_id = 'c1'`); got != "1" {
			t.Errorf("条数：%q", got)
		}
	}
}

// 第 57 版：事件记下属于哪一组（同一时刻一起出问题的）；在第 56 版的已有库上升级，已有的事件不在任何组里
func TestMigrate_IncidentCoGroup_ExistingV56Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 56); err != nil {
		t.Fatalf("迁到第 56 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO aiops_incidents (id, cluster_id, state, severity, subject, root_cause, peak_risk, started_at, created_at, source)
		VALUES ('inc-old', 'c1', 'recovery', 'high', '_cluster/host/a.example.com', '', 0.7, '2026-12-07T13:10:14Z', '2026-12-07T13:10:14Z', 'detector')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got := scalar(t, db, `SELECT cogroup_id FROM aiops_incidents WHERE id = 'inc-old'`); got != "" {
		t.Errorf("已有的事件不在任何组里：%q", got)
	}

	empty := openTestDB(t)
	if err := migrate(empty); err != nil {
		t.Fatalf("空库: %v", err)
	}
	if _, err := empty.Exec(`INSERT INTO aiops_incidents (id, cluster_id, state, severity, subject, root_cause, peak_risk, started_at, created_at, source, cogroup_id)
		VALUES ('inc-new', 'c1', 'warning', 'high', '_cluster/host/b.example.com', '', 0.7, '2026-12-07T13:10:14Z', '2026-12-07T13:10:14Z', 'detector', 'inc-rep')`); err != nil {
		t.Fatalf("新列应可写：%v", err)
	}
	if got := scalar(t, empty, `SELECT id FROM aiops_incidents WHERE cogroup_id = 'inc-rep'`); got != "inc-new" {
		t.Errorf("按组查：%q", got)
	}
}

// 第 58 版：事件记下按副本归组的规则（重启后照样归组）；在第 57 版的已有库上升级，已有的事件为空串
func TestMigrate_IncidentCoGroupRule_ExistingV57Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 57); err != nil {
		t.Fatalf("迁到第 57 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO aiops_incidents (id, cluster_id, state, severity, subject, root_cause, peak_risk, started_at, created_at, source, cogroup_id)
		VALUES ('inc-old', 'c1', 'warning', 'medium', 'shop/pod/cache-0', 'shop/pod/cache-0', 0.7, '2026-12-08T09:00:00Z', '2026-12-08T09:00:00Z', 'detected', 'inc-old')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got := scalar(t, db, `SELECT cogroup_rule FROM aiops_incidents WHERE id = 'inc-old'`); got != "" {
		t.Errorf("已有的事件规则为空串：%q", got)
	}
	if got := scalar(t, db, `SELECT cogroup_id FROM aiops_incidents WHERE id = 'inc-old'`); got != "inc-old" {
		t.Errorf("已有的组照旧：%q", got)
	}

	empty := openTestDB(t)
	if err := migrate(empty); err != nil {
		t.Fatalf("空库: %v", err)
	}
	if _, err := empty.Exec(`INSERT INTO aiops_incidents (id, cluster_id, state, severity, subject, root_cause, peak_risk, started_at, created_at, source, cogroup_rule)
		VALUES ('inc-new', 'c1', 'warning', 'medium', 'shop/pod/cache-1', '', 0.7, '2026-12-08T09:00:00Z', '2026-12-08T09:00:00Z', 'detected', 'replica:shop/x/y/cache')`); err != nil {
		t.Fatalf("新列应可写：%v", err)
	}
	if got := scalar(t, empty, `SELECT cogroup_rule FROM aiops_incidents WHERE id = 'inc-new'`); got != "replica:shop/x/y/cache" {
		t.Errorf("读回：%q", got)
	}
}

// 第 59 版：已经软删除的模型服务清空 API Key；没删的不动。上一版本的已有库升级，空库照常
func TestMigrate_DeletedProviderKeysCleared_ExistingV58Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 58); err != nil {
		t.Fatalf("迁到第 58 版: %v", err)
	}
	for _, row := range []struct {
		name, deletedAt any
	}{{"live", nil}, {"gone", "2026-12-01T00:00:00Z"}} {
		if _, err := db.Exec(`INSERT INTO ai_providers (name, provider, api_key, model, created_at, updated_at, deleted_at)
			VALUES (?, 'openai', 'enc:placeholder-ciphertext', 'm', '2026-11-01T00:00:00Z', '2026-11-01T00:00:00Z', ?)`, row.name, row.deletedAt); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got := scalar(t, db, `SELECT api_key FROM ai_providers WHERE name = 'gone'`); got != "" {
		t.Errorf("软删除的行 api_key 应清空：%q", got)
	}
	if got := scalar(t, db, `SELECT api_key FROM ai_providers WHERE name = 'live'`); got != "enc:placeholder-ciphertext" {
		t.Errorf("没删的行不动：%q", got)
	}
	if got := scalar(t, db, `SELECT deleted_at FROM ai_providers WHERE name = 'gone'`); got != "2026-12-01T00:00:00Z" {
		t.Errorf("deleted_at 不动：%q", got)
	}

	empty := openTestDB(t)
	if err := migrate(empty); err != nil {
		t.Fatalf("空库: %v", err)
	}
	if got, want := schemaVersion(t, empty), latestVersion(t); got != want || got < 59 {
		t.Errorf("空库版本 %d，want %d（≥ 59）", got, want)
	}
}

// 第 60 版：角色预算加读缓存的日 / 月用量（已有行为 0，输入用量不动）。上一版本的已有库升级，空库照常
func TestMigrate_BudgetCacheRead_ExistingV59Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 59); err != nil {
		t.Fatalf("迁到第 59 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO ai_role_budget (role, monthly_input_tokens_used, updated_at) VALUES ('chat', 123456, '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got := scalar(t, db, `SELECT monthly_cache_read_tokens_used || '/' || daily_cache_read_tokens_used || '/' || monthly_input_tokens_used FROM ai_role_budget WHERE role = 'chat'`); got != "0/0/123456" {
		t.Errorf("已有行：读缓存为 0、输入用量不动：%q", got)
	}

	empty := openTestDB(t)
	if err := migrate(empty); err != nil {
		t.Fatalf("空库: %v", err)
	}
	if got, want := schemaVersion(t, empty), latestVersion(t); got != want || got < 60 {
		t.Errorf("空库版本 %d，want %d（≥ 60）", got, want)
	}
	if got := scalar(t, empty, `SELECT COUNT(*) FROM ai_role_budget WHERE daily_cache_read_tokens_used = 0 AND monthly_cache_read_tokens_used = 0`); got != "3" {
		t.Errorf("种子行的读缓存为 0：%q", got)
	}
}

// 第 61 版：节点上次见到的开机编号与内核版本（判重启用）。上一版本的已有库升级后是空表；空库可写可读
func TestMigrate_NodeBoots_ExistingV60Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 60); err != nil {
		t.Fatalf("迁到第 60 版: %v", err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got := scalar(t, db, `SELECT COUNT(*) FROM node_boots`); got != "0" {
		t.Errorf("升级后是空表：%q", got)
	}

	empty := openTestDB(t)
	if err := migrate(empty); err != nil {
		t.Fatalf("空库: %v", err)
	}
	if _, err := empty.Exec(`INSERT INTO node_boots (cluster_id, node, boot_id, kernel_version, seen_at)
		VALUES ('c1', 'n1', '00000000-0000-0000-0000-000000000001', '6.8.0-1', '2026-12-09T09:00:00Z')`); err != nil {
		t.Fatalf("新表应可写：%v", err)
	}
	if _, err := empty.Exec(`INSERT INTO node_boots (cluster_id, node, boot_id, kernel_version, seen_at)
		VALUES ('c1', 'n1', 'x', 'y', '2026-12-09T09:00:00Z')`); err == nil {
		t.Error("同一个集群同一台节点只有一行")
	}
	if got := scalar(t, empty, `SELECT kernel_version FROM node_boots WHERE cluster_id = 'c1' AND node = 'n1'`); got != "6.8.0-1" {
		t.Errorf("读回：%q", got)
	}
}

// 第 62 版：已有的时间线与证据行升级后给模型的原文为空串（读的一方退回原文），新列可写
func TestMigrate_IncidentModelDetail_ExistingV61Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 61); err != nil {
		t.Fatalf("迁到第 61 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO aiops_incident_timeline (incident_id, timestamp, event_type, entity_key, detail)
		VALUES ('inc-1', '2026-12-01T00:00:00Z', 'anomaly_detected', 'ns-a/pod/web-1', '容器异常: 容器 web: 内存超限被终止')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO aiops_incident_signals (incident_id, entity_key, metric, first_seen, last_seen, hits, max_score, detail, reason)
		VALUES ('inc-1', 'ns-a/pod/web-1', 'container_anomaly', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z', 1, 0.95, '容器 web: 内存超限被终止', 'OOMKilled')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	var timelineModel, signalModel string
	if err := db.QueryRow(`SELECT model_detail FROM aiops_incident_timeline WHERE incident_id = 'inc-1'`).Scan(&timelineModel); err != nil || timelineModel != "" {
		t.Errorf("旧时间线行：%q %v", timelineModel, err)
	}
	if err := db.QueryRow(`SELECT model_detail FROM aiops_incident_signals WHERE incident_id = 'inc-1'`).Scan(&signalModel); err != nil || signalModel != "" {
		t.Errorf("旧证据行：%q %v", signalModel, err)
	}
	if _, err := db.Exec(`UPDATE aiops_incident_signals SET model_detail = '容器 web: OOMKilled' WHERE incident_id = 'inc-1'`); err != nil {
		t.Errorf("新列可写：%v", err)
	}
}

// 第 63 版：删掉把镜像 ID 与镜像引用比成不一致的就地改动记录（from 为空、to 是镜像 ID、模板是引用）；
// 前后都是镜像 ID 的、两边都是引用的、别的种类都留着。空库照常迁
func TestMigrate_PodImageIDVsRefCleared_ExistingV62Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	empty := openTestDB(t)
	if err := migrate(empty); err != nil {
		t.Fatalf("空库 migrate: %v", err)
	}

	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 62); err != nil {
		t.Fatalf("迁到第 62 版: %v", err)
	}
	rows := map[string][2]string{
		"id-vs-ref": {"pod_image_changed", `{"container":"app","from":"","to":"sha256:0000000000000000000000000000000000000000000000000000000000000001","restored":false,"template":"registry.example.com/shop/app:1.2"}`},
		"id-to-id":  {"pod_image_changed", `{"container":"app","from":"sha256:0000000000000000000000000000000000000000000000000000000000000001","to":"sha256:0000000000000000000000000000000000000000000000000000000000000002","restored":false,"template":"registry.example.com/shop/app:1.2"}`},
		"ref-only":  {"pod_image_changed", `{"container":"app","from":"","to":"registry.example.com/shop/app:debug","restored":false,"template":"registry.example.com/shop/app:1.2"}`},
		"no-tpl":    {"pod_image_changed", `{"container":"sidecar","from":"","to":"sha256:0000000000000000000000000000000000000000000000000000000000000003","restored":false}`},
		"rollout":   {"rollout", `{"from":"","to":"sha256:0000000000000000000000000000000000000000000000000000000000000004","template":"registry.example.com/shop/app:1.2"}`},
		"bad-json":  {"pod_image_changed", `not json`},
	}
	for id, r := range rows {
		if _, err := db.Exec(`INSERT INTO change_events (id, cluster_id, at, kind, entity_key, detail, actor, source, origin)
			VALUES (?, 'c1', '2026-12-01T00:00:00Z', ?, 'shop/pod/app-1', ?, '', 'k8s', 'unknown')`, id, r[0], r[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got, want := scalar(t, db, `SELECT group_concat(id, ',') FROM (SELECT id FROM change_events ORDER BY id)`), "bad-json,id-to-id,no-tpl,ref-only,rollout"; got != want {
		t.Errorf("剩下 %q，期望 %q", got, want)
	}
}

// 第 66 版：已有的错误种类升级后环境、旧指纹为空串（它自己的指纹就是旧指纹），新列可写；空库照样建出来
func TestMigrate_ErrorGroupsEnv_ExistingV65Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 65); err != nil {
		t.Fatalf("迁到第 65 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO error_groups (cluster_id, fingerprint, service, namespace, error_type, operation, first_seen, last_seen, known_by, known_at, scheme)
		VALUES ('c1', 'aaaaaaaaaaaaaaaa', 'checkout', 'shop', 'Timeout', 'POST /pay', '2026-12-01T00:00:00Z', '2026-12-01T01:00:00Z', 'alice', '2026-12-01T02:00:00Z', 3)`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got, want := schemaVersion(t, db), latestVersion(t); got != want {
		t.Errorf("版本 = %d, want %d", got, want)
	}
	var env, legacy, knownBy string
	if err := db.QueryRow(`SELECT environment, legacy_fingerprint, known_by FROM error_groups WHERE fingerprint = 'aaaaaaaaaaaaaaaa'`).Scan(&env, &legacy, &knownBy); err != nil {
		t.Fatal(err)
	}
	if env != "" || legacy != "" || knownBy != "alice" {
		t.Errorf("已有的一行：环境 %q 旧指纹 %q 已知 %q", env, legacy, knownBy)
	}
	if _, err := db.Exec(`INSERT INTO error_groups (cluster_id, fingerprint, service, namespace, error_type, operation, first_seen, last_seen, environment, legacy_fingerprint)
		VALUES ('c1', 'bbbbbbbbbbbbbbbb', 'checkout', 'shop', 'Timeout', 'POST /pay', '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z', 'prod', 'aaaaaaaaaaaaaaaa')`); err != nil {
		t.Errorf("新列可写：%v", err)
	}

	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	if _, err := fresh.Exec(`SELECT environment, legacy_fingerprint FROM error_groups`); err != nil {
		t.Errorf("空库也有新列：%v", err)
	}
}

// 第 67 版：链路服务与 Deployment 的对应按环境分、带 K8s 命名空间（主键加环境，重建表），另记见过的服务环境。
// 第 66 版的已有库：已有的行环境与 K8s 命名空间为空串、其余不变；同名服务两个环境各一行；空库同样
func TestMigrate_TracedWorkloadsEnv_ExistingV66Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 66); err != nil {
		t.Fatalf("迁到第 66 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO traced_service_workloads (cluster_id, namespace, service, deployment, last_seen, confirmed_at)
		VALUES ('c1', 'shop', 'checkout', 'checkout', '2026-12-04T00:00:00Z', '2026-12-04T01:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("从第 66 版升级: %v", err)
	}
	if got := scalar(t, db, `SELECT environment || '|' || k8s_namespace || '|' || deployment || '|' || last_seen || '|' || confirmed_at FROM traced_service_workloads WHERE service = 'checkout'`); got != "||checkout|2026-12-04T00:00:00Z|2026-12-04T01:00:00Z" {
		t.Errorf("已有的一行：%q", got)
	}
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	for name, d := range map[string]*sql.DB{"第 66 版的已有库": db, "空库": fresh} {
		for _, env := range []string{"dev", "prod"} {
			if _, err := d.Exec(`INSERT INTO traced_service_workloads (cluster_id, namespace, service, environment, k8s_namespace, deployment, last_seen, confirmed_at)
				VALUES ('c1', 'shop', 'cart', ?, ?, 'cart', '2026-12-04T00:00:00Z', '2026-12-04T00:00:00Z')`, env, "shop-"+env); err != nil {
				t.Errorf("%s：同名服务两个环境各一行：%v", name, err)
			}
		}
		if _, err := d.Exec(`INSERT INTO traced_service_workloads (cluster_id, namespace, service, environment, k8s_namespace, deployment, last_seen, confirmed_at)
			VALUES ('c1', 'shop', 'cart', 'dev', 'x', 'cart', '2026-12-04T00:00:00Z', '2026-12-04T00:00:00Z')`); err == nil {
			t.Errorf("%s：同一个（命名空间，服务名，环境）只能一行", name)
		}
		if _, err := d.Exec(`INSERT INTO known_service_envs (cluster_id, namespace, service, k8s_namespace, environment, last_seen)
			VALUES ('c1', 'shop', 'cart', 'shop-dev', 'dev', '2026-12-04T00:00:00Z')`); err != nil {
			t.Errorf("%s：见过的服务环境可写：%v", name, err)
		}
	}
}

// 第 69 版：错误分组加 split_from（按日志里的异常类型分出来的一种，拆之前是哪一种）。
// 第 68 版的已有库：已有的行为空串、其余不变（指纹、已知照旧）；空库同样有这一列
func TestMigrate_ErrorGroupsSplitFrom_ExistingV68Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 68); err != nil {
		t.Fatalf("迁到第 68 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO error_groups (cluster_id, fingerprint, service, namespace, error_type, operation, first_seen, last_seen, known_by, known_at, scheme, environment, legacy_fingerprint)
		VALUES ('c1', 'aaaaaaaaaaaaaaaa', 'checkout', 'shop', '', 'POST /pay', '2026-12-01T00:00:00Z', '2026-12-01T01:00:00Z', 'alice', '2026-12-01T02:00:00Z', 4, 'prod', 'cccccccccccccccc')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got, want := schemaVersion(t, db), latestVersion(t); got != want {
		t.Errorf("版本 = %d, want %d", got, want)
	}
	var splitFrom, legacy, knownBy string
	if err := db.QueryRow(`SELECT split_from, legacy_fingerprint, known_by FROM error_groups WHERE fingerprint = 'aaaaaaaaaaaaaaaa'`).Scan(&splitFrom, &legacy, &knownBy); err != nil {
		t.Fatal(err)
	}
	if splitFrom != "" || legacy != "cccccccccccccccc" || knownBy != "alice" {
		t.Errorf("已有的一行：拆之前 %q 旧指纹 %q 已知 %q", splitFrom, legacy, knownBy)
	}
	if _, err := db.Exec(`INSERT INTO error_groups (cluster_id, fingerprint, service, namespace, error_type, operation, first_seen, last_seen, environment, legacy_fingerprint, split_from)
		VALUES ('c1', 'bbbbbbbbbbbbbbbb', 'checkout', 'shop', 'CardDeclined', 'POST /pay', '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z', 'prod', 'dddddddddddddddd', 'aaaaaaaaaaaaaaaa')`); err != nil {
		t.Errorf("新列可写：%v", err)
	}

	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	if _, err := fresh.Exec(`SELECT split_from FROM error_groups WHERE cluster_id = 'c1' AND split_from = ''`); err != nil {
		t.Errorf("空库也有新列：%v", err)
	}
}
