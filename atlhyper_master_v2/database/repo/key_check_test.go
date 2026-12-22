package repo_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
)

const keyCheckSettingKey = "encryption.key_check"

func checkKey(t *testing.T, db *database.DB) (repo.KeyCheckResult, error) {
	t.Helper()
	return repo.CheckEncryptionKey(context.Background(), db, sqlite.NewDialect(), repo.KeyCheckOptions{})
}

func mustCheckKey(t *testing.T, db *database.DB, want repo.KeyCheckOutcome) repo.KeyCheckResult {
	t.Helper()
	got, err := checkKey(t, db)
	if err != nil || got.Outcome != want {
		t.Fatalf("(%+v, %v)，want %s", got, err, want)
	}
	return got
}

func hasKeyCheck(t *testing.T, db *database.DB) bool {
	t.Helper()
	s, err := db.Settings.Get(context.Background(), keyCheckSettingKey)
	if err != nil {
		t.Fatal(err)
	}
	return s != nil
}

// createProviderWithKey 用 secret 加密写一条模型凭据（直接写密文，模拟旧版本留下的行）
func createProviderWithKey(t *testing.T, db *database.DB, name, secret string) int64 {
	t.Helper()
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	p := &database.AIProvider{Name: name, Provider: "openai", Model: "m", CreatedAt: now, UpdatedAt: now}
	if err := db.AIProvider.Create(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Conn.ExecContext(ctx, "UPDATE ai_providers SET api_key = ? WHERE id = ?", sealWithKey(t, secret, rekeyAPIKey), p.ID); err != nil {
		t.Fatal(err)
	}
	return p.ID
}

// 新库：写入校验值；再启动就是 matched
func TestCheckEncryptionKey_NewDatabase(t *testing.T) {
	setKeys(t, rekeyPrimaryKey)
	db := openTestDB(t)
	if got := mustCheckKey(t, db, repo.KeyCheckCreated); got.Probed != 0 {
		t.Errorf("新库没有可试解的凭据：%+v", got)
	}
	mustCheckKey(t, db, repo.KeyCheckMatched)
}

// 旧库（没有校验值）、密钥对：试解已有凭据解得开 ⇒ 写入校验值，之后 matched
func TestCheckEncryptionKey_LegacyDatabaseRightKey(t *testing.T) {
	setKeys(t, rekeyPrimaryKey)
	db := openTestDB(t)
	createProviderWithKey(t, db, "p", rekeyPrimaryKey)
	if got := mustCheckKey(t, db, repo.KeyCheckCreated); got.Probed != 1 {
		t.Errorf("应试解 1 条：%+v", got)
	}
	mustCheckKey(t, db, repo.KeyCheckMatched)
}

// 旧库、密钥错：已有加密凭据一条都解不开 ⇒ 不匹配，不写校验值（不把错的密钥钉进去），凭据原样
func TestCheckEncryptionKey_LegacyDatabaseWrongKey(t *testing.T) {
	setKeys(t, rekeyPrimaryKey)
	db := openTestDB(t)
	id := createProviderWithKey(t, db, "p", rekeyPrimaryKey)
	var before string
	_ = db.Conn.QueryRow("SELECT api_key FROM ai_providers WHERE id = ?", id).Scan(&before)

	setKeys(t, rekeyUnknownKey)
	if _, err := checkKey(t, db); !errors.Is(err, database.ErrEncryptionKeyMismatch) {
		t.Fatalf("err=%v，want ErrEncryptionKeyMismatch", err)
	}
	if hasKeyCheck(t, db) {
		t.Error("密钥错时不该写校验值")
	}
	var after string
	_ = db.Conn.QueryRow("SELECT api_key FROM ai_providers WHERE id = ?", id).Scan(&after)
	if after != before {
		t.Error("凭据被改动了")
	}

	// 阳性对照：换回对的密钥照常
	setKeys(t, rekeyPrimaryKey)
	mustCheckKey(t, db, repo.KeyCheckCreated)
}

// 旧库只有部分凭据解不开（此前就容忍的）：有一条解得开就照常；只有历史明文、没有加密凭据的也照常
func TestCheckEncryptionKey_LegacyDatabasePartlyUndecryptable(t *testing.T) {
	setKeys(t, rekeyPrimaryKey)
	db := openTestDB(t)
	createProviderWithKey(t, db, "lost", rekeyUnknownKey)
	createProviderWithKey(t, db, "ok", rekeyPrimaryKey)
	if got := mustCheckKey(t, db, repo.KeyCheckCreated); got.Probed != 2 {
		t.Errorf("应试解 2 条：%+v", got)
	}

	plain := openTestDB(t)
	plainID := createProviderWithKey(t, plain, "plain", rekeyPrimaryKey)
	if _, err := plain.Conn.Exec("UPDATE ai_providers SET api_key = 'plain-api-key-placeholder' WHERE id = ?", plainID); err != nil {
		t.Fatal(err)
	}
	if got := mustCheckKey(t, plain, repo.KeyCheckCreated); got.Probed != 0 {
		t.Errorf("历史明文不算加密凭据：%+v", got)
	}
}

// 旧库在换密钥的同时升级：凭据只有旧密钥解得开（旧密钥配在 previous 里）⇒ 照常，校验值用当前密钥写
func TestCheckEncryptionKey_LegacyDatabaseDuringRotation(t *testing.T) {
	setKeys(t, rekeyLegacyKey)
	db := openTestDB(t)
	createProviderWithKey(t, db, "p", rekeyLegacyKey)
	setKeys(t, rekeyPrimaryKey, rekeyLegacyKey)
	mustCheckKey(t, db, repo.KeyCheckCreated)
	setKeys(t, rekeyPrimaryKey)
	mustCheckKey(t, db, repo.KeyCheckMatched)
}

// 有校验值后换密钥：旧密钥配在 previous 里 ⇒ rotated 并改用当前密钥重写；没配旧密钥 ⇒ 不匹配
func TestCheckEncryptionKey_RotationAndWrongKey(t *testing.T) {
	setKeys(t, rekeyLegacyKey)
	db := openTestDB(t)
	mustCheckKey(t, db, repo.KeyCheckCreated)

	setKeys(t, rekeyPrimaryKey)
	if _, err := checkKey(t, db); !errors.Is(err, database.ErrEncryptionKeyMismatch) {
		t.Fatalf("没配旧密钥：err=%v，want ErrEncryptionKeyMismatch", err)
	}

	setKeys(t, rekeyPrimaryKey, rekeyLegacyKey)
	mustCheckKey(t, db, repo.KeyCheckRotated)
	setKeys(t, rekeyPrimaryKey)
	mustCheckKey(t, db, repo.KeyCheckMatched)
}

// 校验值被改成明文或别的值：核对不了 ⇒ 不匹配
func TestCheckEncryptionKey_TamperedValue(t *testing.T) {
	setKeys(t, rekeyPrimaryKey)
	db := openTestDB(t)
	for _, value := range []string{`"not-encrypted"`, `"` + sealWithKey(t, rekeyPrimaryKey, "other-plaintext") + `"`} {
		if err := db.Settings.Set(context.Background(), &database.Setting{Key: keyCheckSettingKey, Value: value}); err != nil {
			t.Fatal(err)
		}
		if _, err := checkKey(t, db); !errors.Is(err, database.ErrEncryptionKeyMismatch) {
			t.Errorf("%s：err=%v，want ErrEncryptionKeyMismatch", value, err)
		}
	}
}

// 没设密钥时拒绝核对
func TestCheckEncryptionKey_RequiresKeyring(t *testing.T) {
	setKeys(t, rekeyPrimaryKey)
	db := openTestDB(t)
	restore := repo.DisableEncryptorForTest()
	defer restore()
	if _, err := checkKey(t, db); err == nil {
		t.Fatal("没设密钥时应报错")
	}
}
