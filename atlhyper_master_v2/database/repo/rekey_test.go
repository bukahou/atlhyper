package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/common/crypto"
)

// 测试用占位密钥（⛔ 都不是真实密钥）
const (
	rekeyLegacyKey  = "legacy-placeholder-key-not-real-0123456789"
	rekeyPrimaryKey = "primary-placeholder-key-not-real-0123456789"
	rekeyUnknownKey = "unknown-placeholder-key-not-real-0123456789"
	rekeyAPIKey     = "api-key-placeholder-not-real"
)

func setKeys(t *testing.T, primary string, previous ...string) {
	t.Helper()
	if err := repo.SetEncryptionKeys(primary, previous...); err != nil {
		t.Fatal(err)
	}
}

func sealWithKey(t *testing.T, secret, plaintext string) string {
	t.Helper()
	enc, err := crypto.NewEncryptor(secret)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := enc.Encrypt(plaintext)
	if err != nil {
		t.Fatal(err)
	}
	return sealed
}

// 换了加密密钥后启动：用旧密钥加密的与历史明文改用当前密钥重新加密，之后只靠当前密钥就能读出；
// 哪把都解不开的原样保留并计数；再跑一次什么都不写
func TestRekeyStoredSecrets_MovesEverythingToPrimaryKey(t *testing.T) {
	ctx := context.Background()
	setKeys(t, rekeyLegacyKey)
	db := openTestDB(t)
	now := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)

	// 旧密钥时代写入的三类凭据
	provider := &database.AIProvider{Name: "legacy", Provider: "anthropic", Model: "m", APIKey: rekeyAPIKey, CreatedAt: now, UpdatedAt: now}
	if err := db.AIProvider.Create(ctx, provider); err != nil {
		t.Fatal(err)
	}
	if err := db.NotifySMTP.Save(ctx, &database.NotifySMTP{Host: "smtp.example.com", Port: 587, User: "u", Password: testSMTPPassword}); err != nil {
		t.Fatal(err)
	}
	receiver := &database.NotifyReceiver{Name: "slack", Type: database.NotifyReceiverSlack, Enabled: true, Slack: &database.SlackConfig{WebhookURL: testWebhookURL}}
	if err := db.NotifyReceiver.Create(ctx, receiver); err != nil {
		t.Fatal(err)
	}
	// 已软删除的一行：界面上看不到，但密文仍在库里，也要改用当前密钥（否则一直依赖旧密钥）
	deletedProvider := &database.AIProvider{Name: "deleted", Provider: "openai", Model: "m", APIKey: "deleted-api-key-placeholder", CreatedAt: now, UpdatedAt: now}
	if err := db.AIProvider.Create(ctx, deletedProvider); err != nil {
		t.Fatal(err)
	}
	if err := db.AIProvider.Delete(ctx, deletedProvider.ID); err != nil {
		t.Fatal(err)
	}
	// 历史明文一行、用谁都不认识的密钥加密的一行
	plainProvider := &database.AIProvider{Name: "plain", Provider: "openai", Model: "m", CreatedAt: now, UpdatedAt: now}
	lostProvider := &database.AIProvider{Name: "lost", Provider: "openai", Model: "m", CreatedAt: now, UpdatedAt: now}
	for _, p := range []*database.AIProvider{plainProvider, lostProvider} {
		if err := db.AIProvider.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Conn.ExecContext(ctx, "UPDATE ai_providers SET api_key = ? WHERE id = ?", "plain-api-key-placeholder", plainProvider.ID); err != nil {
		t.Fatal(err)
	}
	lostSealed := sealWithKey(t, rekeyUnknownKey, "unrecoverable")
	if _, err := db.Conn.ExecContext(ctx, "UPDATE ai_providers SET api_key = ? WHERE id = ?", lostSealed, lostProvider.ID); err != nil {
		t.Fatal(err)
	}

	// 换成新密钥（旧密钥只用于解密）后重新加密
	setKeys(t, rekeyPrimaryKey, rekeyLegacyKey)
	report, err := repo.RekeyStoredSecrets(ctx, db, sqlite.NewDialect())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]repo.RekeyCounts{
		"ai_providers":     {Rotated: 2, Plaintext: 1, Undecryptable: 1},
		"notify_smtp":      {Rotated: 1},
		"notify_receivers": {Rotated: 1},
	}
	for store, w := range want {
		if got := report[store]; got != w {
			t.Errorf("%s: %+v, want %+v", store, got, w)
		}
	}

	// 只用当前密钥也能读出全部（旧密钥不再需要）
	setKeys(t, rekeyPrimaryKey)
	if got, err := db.AIProvider.GetByID(ctx, provider.ID); err != nil || got.APIKey != rekeyAPIKey {
		t.Errorf("API Key = (%q, %v)", got.APIKey, err)
	}
	if got, err := db.AIProvider.GetByID(ctx, plainProvider.ID); err != nil || got.APIKey != "plain-api-key-placeholder" {
		t.Errorf("历史明文的 API Key = (%q, %v)", got.APIKey, err)
	}
	if smtp, err := db.NotifySMTP.Get(ctx); err != nil || smtp == nil || smtp.Password != testSMTPPassword {
		t.Errorf("发件设置 = (%+v, %v)", smtp, err)
	}
	if got, err := db.NotifyReceiver.GetByID(ctx, receiver.ID); err != nil || got == nil || got.Slack == nil || got.Slack.WebhookURL != testWebhookURL {
		t.Errorf("接收人配置 = (%+v, %v)", got, err)
	}
	// 软删除的那行：只用当前密钥就能解开
	var deletedSealed string
	if err := db.Conn.QueryRowContext(ctx, "SELECT api_key FROM ai_providers WHERE id = ?", deletedProvider.ID).Scan(&deletedSealed); err != nil {
		t.Fatal(err)
	}
	primaryOnly, err := crypto.NewKeyring(rekeyPrimaryKey)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := primaryOnly.Decrypt(deletedSealed); err != nil || got != "deleted-api-key-placeholder" {
		t.Errorf("软删除行的 API Key 未改用当前密钥: (%q, %v)", got, err)
	}
	// 解不开的那行原样保留（不覆盖、不清空）
	var stored string
	if err := db.Conn.QueryRowContext(ctx, "SELECT api_key FROM ai_providers WHERE id = ?", lostProvider.ID).Scan(&stored); err != nil || stored != lostSealed {
		t.Errorf("解不开的密文被改动了: err=%v", err)
	}

	// 幂等：再跑一次只剩解不开的那行
	setKeys(t, rekeyPrimaryKey, rekeyLegacyKey)
	again, err := repo.RekeyStoredSecrets(ctx, db, sqlite.NewDialect())
	if err != nil {
		t.Fatal(err)
	}
	for store, got := range again {
		w := repo.RekeyCounts{}
		if store == "ai_providers" {
			w.Undecryptable = 1
		}
		if got != w {
			t.Errorf("第二次 %s: %+v, want %+v", store, got, w)
		}
	}
}

// 新装的空库：三个存储都在报告里，各项为 0，什么都不写
func TestRekeyStoredSecrets_EmptyDatabase(t *testing.T) {
	setKeys(t, rekeyPrimaryKey, rekeyLegacyKey)
	db := openTestDB(t)
	report, err := repo.RekeyStoredSecrets(context.Background(), db, sqlite.NewDialect())
	if err != nil {
		t.Fatal(err)
	}
	for _, store := range []string{"ai_providers", "notify_smtp", "notify_receivers"} {
		got, ok := report[store]
		if !ok || got != (repo.RekeyCounts{}) {
			t.Errorf("%s: (%+v, 在报告里=%v), want 各项为 0", store, got, ok)
		}
	}
	if len(report) != 3 {
		t.Errorf("报告里有 %d 个存储，want 3", len(report))
	}
}

// 没设密钥时拒绝重新加密（不会把明文当成已处理）
func TestRekeyStoredSecrets_RequiresKeyring(t *testing.T) {
	setKeys(t, rekeyPrimaryKey)
	db := openTestDB(t)
	restore := repo.DisableEncryptorForTest()
	defer restore()
	if _, err := repo.RekeyStoredSecrets(context.Background(), db, sqlite.NewDialect()); err == nil {
		t.Fatal("没设密钥时应报错")
	}
}
