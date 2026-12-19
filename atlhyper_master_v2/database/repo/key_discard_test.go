package repo_test

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
)

// 测试用占位密钥（⛔ 都不是真实密钥）：丢掉的那把、配在 previous 里的旧密钥、新配的密钥
const (
	discardLostKey = "lost-placeholder-key-not-real-0123456789ab"
	discardPrevKey = "prev-placeholder-key-not-real-0123456789ab"
	discardNewKey  = "new-placeholder-key-not-real-0123456789abc"
)

func checkKeyWith(t *testing.T, db *database.DB, discard string) (repo.KeyCheckResult, error) {
	t.Helper()
	return repo.CheckEncryptionKey(context.Background(), db, sqlite.NewDialect(), repo.KeyCheckOptions{DiscardUndecryptable: discard})
}

// mismatchOf 不匹配的错误：errors.Is 认得出 ErrEncryptionKeyMismatch，且带这一次的指纹
func mismatchOf(t *testing.T, err error) *repo.KeyMismatchError {
	t.Helper()
	var mismatch *repo.KeyMismatchError
	if !errors.Is(err, database.ErrEncryptionKeyMismatch) || !errors.As(err, &mismatch) || mismatch.Fingerprint == "" {
		t.Fatalf("err=%v，want 带指纹的 KeyMismatchError", err)
	}
	return mismatch
}

// rawSecrets 三个存储里原样的值（模型 id → API Key 密文、发件设置、接收人 id → 配置密文）与校验值
type rawSecrets struct {
	apiKeys   map[int64]string
	smtp      string
	receivers map[int64]string
	keyCheck  string
}

func readRawSecrets(t *testing.T, db *database.DB) rawSecrets {
	t.Helper()
	out := rawSecrets{apiKeys: map[int64]string{}, receivers: map[int64]string{}}
	scan := func(query string, into map[int64]string) {
		rows, err := db.Conn.Query(query)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var v string
			if err := rows.Scan(&id, &v); err != nil {
				t.Fatal(err)
			}
			into[id] = v
		}
	}
	scan("SELECT id, api_key FROM ai_providers", out.apiKeys)
	scan("SELECT id, config FROM notify_receivers", out.receivers)
	_ = db.Conn.QueryRow("SELECT config FROM notify_smtp WHERE id = 1").Scan(&out.smtp)
	_ = db.Conn.QueryRow("SELECT value FROM settings WHERE key = ?", keyCheckSettingKey).Scan(&out.keyCheck)
	return out
}

func sameRaw(a, b rawSecrets) bool {
	if a.smtp != b.smtp || a.keyCheck != b.keyCheck || len(a.apiKeys) != len(b.apiKeys) || len(a.receivers) != len(b.receivers) {
		return false
	}
	for id, v := range a.apiKeys {
		if b.apiKeys[id] != v {
			return false
		}
	}
	for id, v := range a.receivers {
		if b.receivers[id] != v {
			return false
		}
	}
	return true
}

// lostKeyDatabase 用 discardLostKey 建库（校验值、模型 / 发件 / 接收人各一条），另有一条模型凭据用 discardPrevKey 加密；
// 之后换成 discardNewKey + previous=discardPrevKey：丢掉的那把不在了
func lostKeyDatabase(t *testing.T) (db *database.DB, lostID, keptID, receiverID int64) {
	t.Helper()
	ctx := context.Background()
	setKeys(t, discardLostKey)
	db = openTestDB(t)
	mustCheckKey(t, db, repo.KeyCheckCreated)
	lostID = createProviderWithKey(t, db, "lost", discardLostKey)
	keptID = createProviderWithKey(t, db, "kept", discardPrevKey)
	if err := db.NotifySMTP.Save(ctx, &database.NotifySMTP{Host: "smtp.example.com", Port: 587, User: "u", Password: testSMTPPassword}); err != nil {
		t.Fatal(err)
	}
	receiver := &database.NotifyReceiver{Name: "slack", Type: database.NotifyReceiverSlack, Enabled: true, Slack: &database.SlackConfig{WebhookURL: testWebhookURL}}
	if err := db.NotifyReceiver.Create(ctx, receiver); err != nil {
		t.Fatal(err)
	}
	setKeys(t, discardNewKey, discardPrevKey)
	return db, lostID, keptID, receiver.ID
}

// 密钥丢了：不设开关 / 开关的值不对 ⇒ 启动失败、什么都不动；值等于这一次的指纹 ⇒ 只清解不开的、用当前密钥重写校验值，
// 解得开的原样；再用同一把密钥核对是 matched；开关留着、以后又配错密钥 ⇒ 指纹变了，不再清
func TestCheckEncryptionKey_DiscardBoundToThisMismatch(t *testing.T) {
	ctx := context.Background()
	db, lostID, keptID, receiverID := lostKeyDatabase(t)
	before := readRawSecrets(t, db)

	_, err := checkKeyWith(t, db, "")
	mismatch := mismatchOf(t, err)
	want := map[string]int{repo.StoreAIProviders: 1, repo.StoreNotifySMTP: 1, repo.StoreNotifyReceivers: 1}
	for store, n := range want {
		if mismatch.Undecryptable[store] != n {
			t.Errorf("报错里 %s 解不开 %d 条，want %d（%v）", store, mismatch.Undecryptable[store], n, mismatch.Undecryptable)
		}
	}
	if mismatch.SwitchValueWrong {
		t.Error("没设开关不算值不对")
	}
	if !sameRaw(before, readRawSecrets(t, db)) {
		t.Fatal("没设开关时什么都不该动")
	}
	if again := mismatchOf(t, func() error { _, err := checkKeyWith(t, db, ""); return err }()); again.Fingerprint != mismatch.Fingerprint {
		t.Errorf("库没变时指纹不变：%s / %s", mismatch.Fingerprint, again.Fingerprint)
	}

	for _, wrong := range []string{"true", "0000000000000000", mismatch.Fingerprint + "0"} {
		_, err := checkKeyWith(t, db, wrong)
		if m := mismatchOf(t, err); !m.SwitchValueWrong || m.Fingerprint != mismatch.Fingerprint {
			t.Errorf("开关值 %q：%+v，want 值不对且给出这一次的指纹", wrong, m)
		}
		if !sameRaw(before, readRawSecrets(t, db)) {
			t.Fatalf("开关值 %q 不对时什么都不该动", wrong)
		}
	}

	got, err := checkKeyWith(t, db, mismatch.Fingerprint)
	if err != nil || got.Outcome != repo.KeyCheckDiscarded {
		t.Fatalf("(%+v, %v)，want discarded", got, err)
	}
	for store, n := range want {
		if got.Discarded[store] != n {
			t.Errorf("清掉 %s %d 条，want %d（%v）", store, got.Discarded[store], n, got.Discarded)
		}
	}
	after := readRawSecrets(t, db)
	if after.apiKeys[lostID] != "" || after.smtp != "" || after.receivers[receiverID] != "" {
		t.Errorf("解不开的应清空：%+v", after)
	}
	if after.apiKeys[keptID] != before.apiKeys[keptID] {
		t.Error("解得开的（旧密钥配在 previous 里）不该动")
	}
	if after.keyCheck == "" || after.keyCheck == before.keyCheck {
		t.Error("校验值应用当前密钥重写")
	}
	// 清掉的读出来是「未填写 / 未配置」，解得开的照常读出
	if p, err := db.AIProvider.GetByID(ctx, lostID); err != nil || p.APIKey != "" {
		t.Errorf("清掉的模型凭据按未填写：%+v %v", p, err)
	}
	if p, err := db.AIProvider.GetByID(ctx, keptID); err != nil || p.APIKey != rekeyAPIKey {
		t.Errorf("解得开的照常读出：%v", err)
	}
	if s, err := db.NotifySMTP.Get(ctx); err != nil || s != nil {
		t.Errorf("清掉的发件设置按未配置：%+v %v", s, err)
	}
	if r, err := db.NotifyReceiver.GetByID(ctx, receiverID); err != nil || r == nil || r.Slack != nil || r.Name != "slack" || !r.Enabled {
		t.Errorf("清掉的接收人保留名字与开关、配置按未配置：%+v %v", r, err)
	}

	// 同一把密钥、开关留着：核对通过，什么都不清
	snapshot := readRawSecrets(t, db)
	if got, err := checkKeyWith(t, db, mismatch.Fingerprint); err != nil || got.Outcome != repo.KeyCheckMatched {
		t.Fatalf("(%+v, %v)，want matched", got, err)
	}
	if !sameRaw(snapshot, readRawSecrets(t, db)) {
		t.Error("核对通过时开关留着也不该动")
	}

	// 开关留着、以后又配错密钥：指纹不再是那一次的，不清、启动失败
	setKeys(t, rekeyUnknownKey, discardPrevKey)
	_, err = checkKeyWith(t, db, mismatch.Fingerprint)
	if m := mismatchOf(t, err); !m.SwitchValueWrong || m.Fingerprint == mismatch.Fingerprint {
		t.Errorf("又一次不匹配应是新的指纹、旧值对不上：%+v", m)
	}
	if !sameRaw(snapshot, readRawSecrets(t, db)) {
		t.Error("旧的开关值不该在新的不匹配上再清")
	}
}

// 密钥对、开关设着：核对通过，什么都不清（与没设时一样）
func TestCheckEncryptionKey_DiscardIgnoredWhenKeyMatches(t *testing.T) {
	setKeys(t, rekeyPrimaryKey)
	db := openTestDB(t)
	mustCheckKey(t, db, repo.KeyCheckCreated)
	createProviderWithKey(t, db, "lost", rekeyUnknownKey) // 部分解不开（此前就容忍）：不归开关管
	before := readRawSecrets(t, db)
	if got, err := checkKeyWith(t, db, "0123456789abcdef"); err != nil || got.Outcome != repo.KeyCheckMatched {
		t.Fatalf("(%+v, %v)，want matched", got, err)
	}
	if !sameRaw(before, readRawSecrets(t, db)) {
		t.Error("密钥对时什么都不该动")
	}
}

// 改版前的库（没有校验值）、加密凭据一条都解不开：报错带指纹；值对上 ⇒ 清掉、写入校验值，之后 matched
func TestCheckEncryptionKey_DiscardLegacyDatabase(t *testing.T) {
	setKeys(t, discardLostKey)
	db := openTestDB(t)
	id := createProviderWithKey(t, db, "lost", discardLostKey)
	setKeys(t, discardNewKey)

	_, err := checkKeyWith(t, db, "")
	mismatch := mismatchOf(t, err)
	if mismatch.Undecryptable[repo.StoreAIProviders] != 1 || hasKeyCheck(t, db) {
		t.Fatalf("%+v；没设开关时不写校验值", mismatch)
	}
	got, err := checkKeyWith(t, db, mismatch.Fingerprint)
	if err != nil || got.Outcome != repo.KeyCheckDiscarded || got.Discarded[repo.StoreAIProviders] != 1 {
		t.Fatalf("(%+v, %v)", got, err)
	}
	if raw := readRawSecrets(t, db); raw.apiKeys[id] != "" || raw.keyCheck == "" {
		t.Errorf("应清空并写入校验值：%+v", raw)
	}
	mustCheckKey(t, db, repo.KeyCheckMatched)
}

// 校验值被手改（不是 JSON 字符串、不是密文、明文不对）：不匹配、带指纹；值对上 ⇒ 用当前密钥重写，解得开的凭据不动
func TestCheckEncryptionKey_DiscardTamperedValue(t *testing.T) {
	for _, value := range []string{`not-json`, `"not-encrypted"`} {
		setKeys(t, rekeyPrimaryKey)
		db := openTestDB(t)
		id := createProviderWithKey(t, db, "ok", rekeyPrimaryKey)
		if err := db.Settings.Set(context.Background(), &database.Setting{Key: keyCheckSettingKey, Value: value}); err != nil {
			t.Fatal(err)
		}
		_, err := checkKeyWith(t, db, "")
		mismatch := mismatchOf(t, err)
		if got, err := checkKeyWith(t, db, mismatch.Fingerprint); err != nil || got.Outcome != repo.KeyCheckDiscarded || got.Discarded[repo.StoreAIProviders] != 0 {
			t.Fatalf("%s：(%+v, %v)", value, got, err)
		}
		if raw := readRawSecrets(t, db); raw.apiKeys[id] == "" {
			t.Errorf("%s：解得开的凭据不该清", value)
		}
		mustCheckKey(t, db, repo.KeyCheckMatched)
	}
}
