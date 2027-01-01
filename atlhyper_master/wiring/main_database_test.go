package wiring

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/auth/membership/membershiptest"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/store/backup"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitefile"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/common/logger/loggertest"
)

// 测试用占位密钥（⛔ 都不是真实密钥；≥ 32 字节）
const (
	mainDBKeyA = "key-a-placeholder-not-real-0123456789abcdef"
	mainDBKeyB = "key-b-placeholder-not-real-0123456789abcdef"
	mainDBJWT  = "jwt-placeholder-not-real-0123456789abcdef"
	mainDBAPI  = "api-key-placeholder-not-real"

	externalCookieSecret = "external-login-cookie-secret-placeholder-not-real"
)

func mainDBConfig(path, key string, previous ...string) *config.AppConfig {
	cfg := &config.AppConfig{}
	cfg.Database.Type = "sqlite"
	cfg.Database.Path = path
	cfg.Encryption.Key = key
	cfg.Encryption.PreviousKeys = previous
	cfg.JWT.SecretKey = mainDBJWT
	return cfg
}

// openMainDBForTest 打开主库；成功时测试结束自动关掉
func openMainDBForTest(t *testing.T, cfg *config.AppConfig) (*database.DB, error) {
	t.Helper()
	db, _, err := OpenMainDatabase(cfg)
	if err == nil {
		t.Cleanup(func() { db.Conn.Close() })
	}
	return db, err
}

// seedProvider 写一条加密的模型凭据
func seedProvider(t *testing.T, db *database.DB) {
	t.Helper()
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if err := database.AddModelWithKey(context.Background(), db, &database.AIKey{Provider: "anthropic", APIKey: mainDBAPI, CreatedAt: now, UpdatedAt: now},
		&database.AIProvider{Name: "p", Model: "m", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
}

// 用别的密钥打开已有加密凭据的库：启动失败，写明密钥与库不匹配，错误里没有密钥；换回原来的密钥照常起来、凭据读得出
func TestOpenMainDatabase_WrongKeyRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "master.db")
	db, err := openMainDBKeepOpen(t, mainDBConfig(path, mainDBKeyA))
	if err != nil {
		t.Fatal(err)
	}
	seedProvider(t, db)
	db.Conn.Close()

	_, err = openMainDBForTest(t, mainDBConfig(path, mainDBKeyB))
	if !errors.Is(err, database.ErrEncryptionKeyMismatch) {
		t.Fatalf("错的密钥：err=%v，want ErrEncryptionKeyMismatch", err)
	}
	for _, key := range []string{mainDBKeyA, mainDBKeyB, mainDBJWT} {
		if strings.Contains(err.Error(), key) {
			t.Error("错误里不能有密钥")
		}
	}

	// 阳性对照：原来的密钥
	db, err = openMainDBForTest(t, mainDBConfig(path, mainDBKeyA))
	if err != nil {
		t.Fatalf("原来的密钥应照常起来：%v", err)
	}
	providers, err := db.AIProvider.List(context.Background())
	if err != nil || len(providers) != 1 || providers[0].APIKey != mainDBAPI {
		t.Fatalf("凭据应读得出：%v %+v", err, providers)
	}
}

// openMainDBKeepOpen 打开后不自动关（调用方要先关掉再换密钥重开）
func openMainDBKeepOpen(t *testing.T, cfg *config.AppConfig) (*database.DB, error) {
	t.Helper()
	db, _, err := OpenMainDatabase(cfg)
	return db, err
}

// 改版前建的库（没有校验值，dev / prod 现有的库即此形）：密钥对照常起来并补上校验值；
// 密钥错启动失败，且失败在重新加密之前（凭据的密文原样，没被改用错的密钥加密）
func TestOpenMainDatabase_LegacyDatabaseWithoutKeyCheck(t *testing.T) {
	path := filepath.Join(t.TempDir(), "master.db")
	db, err := openMainDBKeepOpen(t, mainDBConfig(path, mainDBKeyA))
	if err != nil {
		t.Fatal(err)
	}
	seedProvider(t, db)
	if _, err := db.Conn.Exec("DELETE FROM settings WHERE key = 'encryption.key_check'"); err != nil {
		t.Fatal(err)
	}
	var sealedBefore string
	if err := db.Conn.QueryRow("SELECT api_key FROM ai_keys").Scan(&sealedBefore); err != nil {
		t.Fatal(err)
	}
	db.Conn.Close()

	if _, err := openMainDBForTest(t, mainDBConfig(path, mainDBKeyB)); !errors.Is(err, database.ErrEncryptionKeyMismatch) {
		t.Fatalf("旧库、密钥错：err=%v，want ErrEncryptionKeyMismatch", err)
	}

	db, err = openMainDBForTest(t, mainDBConfig(path, mainDBKeyA))
	if err != nil {
		t.Fatalf("旧库、密钥对应照常起来：%v", err)
	}
	var sealedAfter string
	if err := db.Conn.QueryRow("SELECT api_key FROM ai_keys").Scan(&sealedAfter); err != nil || sealedAfter != sealedBefore {
		t.Errorf("密钥错的那次启动不该改动凭据：%v", err)
	}
	var checks int
	if err := db.Conn.QueryRow("SELECT COUNT(*) FROM settings WHERE key = 'encryption.key_check'").Scan(&checks); err != nil || checks != 1 {
		t.Errorf("应补上校验值：%d %v", checks, err)
	}
}

// 新库：任意密钥都照常起来（写入校验值）；之后用同一把密钥再开照常
func TestOpenMainDatabase_NewDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "master.db")
	db, err := openMainDBKeepOpen(t, mainDBConfig(path, mainDBKeyB))
	if err != nil {
		t.Fatalf("新库：%v", err)
	}
	db.Conn.Close()
	if _, err := openMainDBForTest(t, mainDBConfig(path, mainDBKeyB)); err != nil {
		t.Fatalf("同一把密钥再开：%v", err)
	}
}

// 密钥丢了：报错写明设哪个开关、会清掉什么，带这一次的指纹；设上指纹 ⇒ 起得来，解不开的模型凭据按未填写，启动日志写清各存储清了几条；
// 同一把密钥、开关留着再起 ⇒ 照常，什么都不再清，提醒去掉开关；不设开关时（现有测试）照旧启动失败
func TestOpenMainDatabase_DiscardUndecryptableWithFingerprint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "master.db")
	db, err := openMainDBKeepOpen(t, mainDBConfig(path, mainDBKeyA))
	if err != nil {
		t.Fatal(err)
	}
	seedProvider(t, db)
	db.Conn.Close()

	_, err = openMainDBForTest(t, mainDBConfig(path, mainDBKeyB))
	var mismatch *repo.KeyMismatchError
	if !errors.As(err, &mismatch) || !strings.Contains(err.Error(), "MASTER_ENCRYPTION_DISCARD_UNDECRYPTABLE="+mismatch.Fingerprint) {
		t.Fatalf("报错应写明开关与这一次的指纹：%v", err)
	}
	for _, key := range []string{mainDBKeyA, mainDBKeyB, mainDBJWT, mainDBAPI} {
		if strings.Contains(err.Error(), key) {
			t.Error("报错里不能有密钥或凭据")
		}
	}

	_, local := loggertest.CaptureExport(t)
	cfg := mainDBConfig(path, mainDBKeyB)
	cfg.Encryption.DiscardUndecryptable = mismatch.Fingerprint
	db, err = openMainDBKeepOpen(t, cfg)
	if err != nil {
		t.Fatalf("设上这一次的指纹应起得来：%v", err)
	}
	providers, err := db.AIProvider.List(context.Background())
	if err != nil || len(providers) != 1 || providers[0].APIKey != "" || providers[0].Name != "p" {
		t.Fatalf("解不开的模型凭据清掉、模型本身还在：%v %+v", err, providers)
	}
	for _, want := range []string{"outcome=discarded", "store=ai_keys count=1", "store=notify_smtp count=0", "store=notify_receivers count=0",
		"store=ai_keys rotated=0 plaintext=0 undecryptable=0"} {
		if !strings.Contains(local.String(), want) {
			t.Errorf("启动日志应有 %q：%s", want, local.String())
		}
	}
	if strings.Contains(local.String(), mainDBAPI) {
		t.Error("日志里不能有凭据内容")
	}
	db.Conn.Close()

	local.Reset()
	if _, err := openMainDBForTest(t, cfg); err != nil {
		t.Fatalf("同一把密钥、开关留着：%v", err)
	}
	if !strings.Contains(local.String(), "outcome=matched") || !strings.Contains(local.String(), "可以去掉这个设置") || strings.Contains(local.String(), "清掉了") {
		t.Errorf("核对通过、什么都不清，提醒去掉开关：%s", local.String())
	}
}

// 上次还原换到一半：启动失败并说清怎么办，⛔ 不在原位建一个空库
func TestOpenMainDatabase_RefusesUnfinishedRestore(t *testing.T) {
	dir := t.TempDir()
	unfinished := filepath.Join(dir, "before-restore-20261201T000000Z.unfinished")
	if err := os.Mkdir(unfinished, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "master.db")
	_, err := openMainDBForTest(t, mainDBConfig(path, mainDBKeyA))
	if err == nil || !strings.Contains(err.Error(), unfinished) {
		t.Fatalf("应启动失败并写出原来的库在哪：%v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("不该建库（err=%v）", err)
	}

	// 做完的还原留下的目录不影响启动
	if err := os.Rename(unfinished, strings.TrimSuffix(unfinished, ".unfinished")); err != nil {
		t.Fatal(err)
	}
	if _, err := openMainDBForTest(t, mainDBConfig(path, mainDBKeyA)); err != nil {
		t.Errorf("还原做完之后应照常启动：%v", err)
	}
}

// 登录、外部程序几处的配置写错时，在打开库之前就报：库没有升级，改对了接着升，换回旧版本也行
func TestOpenMainDatabase_WrongSignInConfigLeavesTheDatabaseAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.db")
	good := func() *config.AppConfig {
		cfg := mainDBConfig(path, mainDBKeyA)
		cfg.Server.PublicURL = "https://atlhyper.example.com"
		cfg.MCP = config.MCPConfig{Enabled: true}
		cfg.OIDC = config.OIDCConfig{Issuer: "https://id.example.com", ClientID: "atlhyper", ClientSecret: "placeholder", CookieSecret: externalCookieSecret, ProviderID: "google", DisplayName: "Google"}
		return cfg
	}
	db, err := openMainDBForTest(t, good())
	if err != nil {
		t.Fatalf("对照：都写对了 %v", err)
	}
	latest := db.SchemaVersion
	if err := db.Conn.Close(); err != nil {
		t.Fatal(err)
	}
	sqlitetest.Downgrade(t, path, latest-1) // 上一版的库：打开它就会升级
	for name, c := range map[string]struct {
		change func(*config.AppConfig)
		want   string
	}{
		"上游名有大写": {func(cfg *config.AppConfig) { cfg.OIDC.ProviderID = "Google" }, "MASTER_OIDC_"},
		"对外地址带着路径": {func(cfg *config.AppConfig) {
			cfg.MCP.Enabled, cfg.Server.PublicURL = false, "https://atlhyper.example.com/app"
		}, "MASTER_PUBLIC_URL"},
		"信任的程序不是一个网址": {func(cfg *config.AppConfig) { cfg.MCP.TrustedPrograms = config.CSVList{"claude"} }, "MASTER_MCP_TRUSTED_PROGRAMS"},
	} {
		cfg := good()
		c.change(cfg)
		if _, err := openMainDBForTest(t, cfg); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s：%v", name, err)
		}
		version, _, err := sqlitefile.LiveSchemaVersion(context.Background(), path)
		if err != nil || version != latest-1 {
			t.Errorf("%s：表结构已经到了第 %d 版（%v），应当没动", name, version, err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "before-upgrade-*")); len(left) != 0 {
		t.Errorf("什么都没做，不该留备份：%v", left)
	}
	if _, err := openMainDBForTest(t, good()); err != nil {
		t.Errorf("改对之后：%v", err)
	}
}

// 主控启动时要升级已有的库：先自动留一份备份；留不成就不升级、启动失败，写明缘由，库还是原来的版本
func TestOpenMainDatabase_BacksUpBeforeUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "master.db")
	db, err := openMainDBKeepOpen(t, mainDBConfig(path, mainDBKeyA))
	if err != nil {
		t.Fatal(err)
	}
	latest := db.SchemaVersion
	backups := func() []string {
		t.Helper()
		found, err := filepath.Glob(filepath.Join(filepath.Dir(path), "before-upgrade-v*"))
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	if len(backups()) != 0 {
		t.Fatalf("新装的空库不该留：%v", backups())
	}
	if err := db.Conn.Close(); err != nil {
		t.Fatal(err)
	}
	sqlitetest.Downgrade(t, path, latest-1)

	realKeep := keepBeforeUpgrade
	t.Cleanup(func() { keepBeforeUpgrade = realKeep })
	keepBeforeUpgrade = func(context.Context, string, backup.Program) (*backup.Taken, error) {
		return nil, &backup.Problem{Code: backup.CodeNoSpace, Message: "空间不够：要 20.0 MiB"}
	}
	_, err = openMainDBForTest(t, mainDBConfig(path, mainDBKeyA))
	var problem *backup.Problem
	if !errors.As(err, &problem) || problem.Code != backup.CodeNoSpace || !strings.Contains(err.Error(), "没有升级") || !strings.Contains(err.Error(), "要 20.0 MiB") {
		t.Errorf("备份留不成时应启动失败并写明缘由：%v", err)
	}
	keepBeforeUpgrade = realKeep
	if version, _, err := sqlitefile.LiveSchemaVersion(context.Background(), path); err != nil || version != latest-1 {
		t.Fatalf("没留成备份却升级了：第 %d 版 %v", version, err)
	}

	db, err = openMainDBForTest(t, mainDBConfig(path, mainDBKeyA))
	if err != nil {
		t.Fatal(err)
	}
	if db.SchemaVersion != latest || len(backups()) != 1 || !strings.Contains(backups()[0], fmt.Sprintf("before-upgrade-v%d-", latest-1)) {
		t.Errorf("版本 %d，备份 %v", db.SchemaVersion, backups())
	}
}

// 打开主库时把开着哪几家外部登录交代给仓库：不开着的那一家的管理员不算进得来
func TestOpenMainDatabase_KnowsWhichProvidersAreOpen(t *testing.T) {
	cfg := mainDBConfig(filepath.Join(t.TempDir(), "master.db"), mainDBKeyA)
	cfg.Server.PublicURL = "https://atlhyper.example.com"
	cfg.OIDC = config.OIDCConfig{Issuer: "https://id.example.com", ClientID: "c", ClientSecret: "placeholder-client-secret", CookieSecret: externalCookieSecret, ProviderID: "google", DisplayName: "Google"}
	db, err := openMainDBForTest(t, cfg)
	if err != nil {
		t.Fatal(err)
	}
	here := membershiptest.External(t, db, membershiptest.ExternalMember{Issuer: "https://id.example.com", Subject: "here", Role: 3})
	membershiptest.External(t, db, membershiptest.ExternalMember{Issuer: "https://gone.example.com", Subject: "gone", Upstream: "gone", Role: 3})
	if usable, err := db.User.UsableAdmins(t.Context()); err != nil || !slices.Equal(usable, []int64{here}) {
		t.Errorf("进得来的管理员 %v %v，应只有 %d", usable, err, here)
	}
}
