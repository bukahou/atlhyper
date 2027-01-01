package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
)

// 占位凭据：不是任何真实系统的 API Key
const testAPIKey = "sk-placeholder-not-a-real-key"

// addModel 建一个模型，给它单独一把密钥（厂商、地址、密钥照 p 上写的）
func addModel(t *testing.T, db *database.DB, p *database.AIProvider) {
	t.Helper()
	k := &database.AIKey{Provider: p.Provider, BaseURL: p.BaseURL, APIKey: p.APIKey, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}
	if err := database.AddModelWithKey(context.Background(), db, k, p); err != nil {
		t.Fatal(err)
	}
}

func storedAPIKey(t *testing.T, db *database.DB, keyID int64) string {
	t.Helper()
	var stored string
	if err := db.Conn.QueryRow("SELECT api_key FROM ai_keys WHERE id = ?", keyID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	return stored
}

// API Key 加密落库、读出解密，模型读出来带着它；加密密钥换过之后解不开：按没填处理并标明，⛔ 不把密文当 API Key 用
func TestAIKey_EncryptedAndNeverLeaksCiphertext(t *testing.T) {
	db := openNotifyTestDB(t) // 设置加密密钥
	ctx := context.Background()
	p := &database.AIProvider{Name: "p", Provider: "openai", BaseURL: "https://api.example.com/v1", Model: "m", APIKey: testAPIKey}
	addModel(t, db, p)
	if stored := storedAPIKey(t, db, p.KeyID); stored == testAPIKey || stored == "" {
		t.Fatalf("库里应是密文，实际 %q", stored)
	}
	got, err := db.AIProvider.GetByID(ctx, p.ID)
	if err != nil || got.APIKey != testAPIKey || got.Provider != "openai" || got.BaseURL != "https://api.example.com/v1" {
		t.Fatalf("模型读出应带着它那把密钥的厂商、地址与原文: %v %+v", err, got)
	}
	if k, err := db.AIKey.GetByID(ctx, p.KeyID); err != nil || k.APIKey != testAPIKey || k.Unreadable {
		t.Fatalf("密钥读出应解密: %v %+v", err, k)
	}

	// 换了加密密钥：解不开
	if err := repo.SetEncryptionKeys("another-test-secret-not-real"); err != nil {
		t.Fatal(err)
	}
	if got, err = db.AIProvider.GetByID(ctx, p.ID); err != nil || got.APIKey != "" {
		t.Errorf("解不开时 API Key 应为空（按未填写处理）: %v %q", err, got.APIKey)
	}
	if list, err := db.AIProvider.List(ctx); err != nil || len(list) != 1 || list[0].APIKey != "" {
		t.Errorf("列表里同样不能带出密文: %v %+v", err, list)
	}
	keys, err := db.AIKey.List(ctx)
	if err != nil || len(keys) != 1 || keys[0].APIKey != "" || !keys[0].Unreadable {
		t.Fatalf("密钥列表：解不开的标明，不带出密文: %v %+v", err, keys)
	}

	// 解不开的只改名字：密文原样留着，加密密钥找回来还能用
	before := storedAPIKey(t, db, p.KeyID)
	renamed := *keys[0]
	renamed.Name = "renamed"
	if ok, err := db.AIKey.UpdateKeepingSecret(ctx, &renamed, keys[0]); !ok || err != nil || storedAPIKey(t, db, p.KeyID) != before {
		t.Errorf("只改名字不该动密文: %v %v", ok, err)
	}
}

// 一把密钥换一次，用着它的模型都用新的；有模型在用时删不掉，模型删了（密钥还在）才删得掉
func TestAIKey_SharedByModels(t *testing.T) {
	db := openNotifyTestDB(t)
	ctx := context.Background()
	first := &database.AIProvider{Name: "first", Provider: "openai", Model: "m1", APIKey: testAPIKey}
	addModel(t, db, first)
	second := &database.AIProvider{Name: "second", KeyID: first.KeyID, Model: "m2"}
	if err := db.AIProvider.Create(ctx, second); err != nil {
		t.Fatal(err)
	}
	k, err := db.AIKey.GetByID(ctx, first.KeyID)
	if err != nil {
		t.Fatal(err)
	}
	k.APIKey, k.UpdatedAt = testAPIKey+"-rotated", time.Now()
	if err := db.AIKey.Replace(ctx, k); err != nil || k.APIKey != testAPIKey+"-rotated" {
		t.Fatalf("换密钥（传进去的那份不改成密文）: %v %q", err, k.APIKey)
	}
	list, err := db.AIProvider.List(ctx)
	if err != nil || len(list) != 2 || list[0].APIKey != testAPIKey+"-rotated" || list[1].APIKey != testAPIKey+"-rotated" {
		t.Fatalf("两个模型都应用新的: %v %+v", err, list)
	}
	for _, p := range []*database.AIProvider{first, second} {
		if deleted, err := db.AIKey.DeleteUnused(ctx, k.ID); deleted || err != nil {
			t.Fatalf("还有模型在用时不该删掉: %v", err)
		}
		if err := db.AIProvider.Delete(ctx, p.ID); err != nil {
			t.Fatal(err)
		}
	}
	if storedAPIKey(t, db, k.ID) == "" {
		t.Error("删模型不动密钥")
	}
	if deleted, err := db.AIKey.DeleteUnused(ctx, k.ID); !deleted || err != nil {
		t.Fatalf("没有模型在用了应删得掉: %v", err)
	}
	if gone, err := db.AIKey.GetByID(ctx, k.ID); gone != nil || err != nil {
		t.Errorf("删掉之后没有了: %+v %v", gone, err)
	}
}

// 只改地址、不换密钥时，库里的去处已经不是刚才看到的（别人刚改过）：不改
func TestAIKey_UpdateKeepingSecretChecksWhatWasSeen(t *testing.T) {
	db := openNotifyTestDB(t)
	ctx := context.Background()
	p := &database.AIProvider{Name: "p", Provider: "openai", BaseURL: "https://api.example.com/v1", Model: "m", APIKey: testAPIKey}
	addModel(t, db, p)
	seen, _ := db.AIKey.GetByID(ctx, p.KeyID)
	moved := *seen
	moved.BaseURL, moved.APIKey = "https://api.example.net/v1", testAPIKey+"-other"
	if err := db.AIKey.Replace(ctx, &moved); err != nil {
		t.Fatal(err)
	}
	mine := *seen
	mine.BaseURL = "https://api.example.com/v2"
	if ok, err := db.AIKey.UpdateKeepingSecret(ctx, &mine, seen); ok || err != nil {
		t.Errorf("别人刚换过地址与密钥，不该把新密钥带到旧地址: %v %v", ok, err)
	}
	if now, _ := db.AIKey.GetByID(ctx, p.KeyID); now.BaseURL != "https://api.example.net/v1" {
		t.Errorf("库里的不该动：%+v", now)
	}
}
