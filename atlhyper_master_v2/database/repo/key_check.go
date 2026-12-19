// atlhyper_master_v2/database/repo/key_check.go
// 启动时核对配置的凭据加密密钥与库是否匹配
package repo

import (
	"context"
	"encoding/json"
	"fmt"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/common/crypto"
)

// keyCheckSettingKey 校验值存在 settings 表里的键（不加表、不加迁移：回退到旧镜像时旧代码不认识这一行，照常起来）
const keyCheckSettingKey = "encryption.key_check"

// keyCheckPlaintext 校验值的明文：用当前密钥加密后存库；AES-GCM 带认证，解得开即密钥对
const keyCheckPlaintext = "atlhyper-encryption-key-check-v1"

// KeyCheckOutcome 核对的结果
type KeyCheckOutcome string

const (
	// KeyCheckMatched 校验值用当前密钥解开
	KeyCheckMatched KeyCheckOutcome = "matched"
	// KeyCheckRotated 校验值用旧密钥解开（换了密钥），已改用当前密钥重写
	KeyCheckRotated KeyCheckOutcome = "rotated"
	// KeyCheckCreated 库里还没有校验值（新库，或旧版本建的库），已用当前密钥写入
	KeyCheckCreated KeyCheckOutcome = "created"
)

// KeyCheckResult 核对结果；Probed 为写入校验值前试解的已存加密凭据条数（只在 created 时有）
type KeyCheckResult struct {
	Outcome KeyCheckOutcome
	Probed  int
}

// CheckEncryptionKey 核对配置的加密密钥（当前密钥 + 只用于解密的旧密钥）与库是否匹配，必须在 RekeyStoredSecrets 之前调用：
// 密钥错时重新加密会把旧密钥时代的凭据改用错的密钥加密。
//
//   - 库里有校验值：解不开 ⇒ ErrEncryptionKeyMismatch；用旧密钥解开 ⇒ 改用当前密钥重写
//   - 库里没有校验值：先拿已存的加密凭据试解，有加密凭据而一条都解不开 ⇒ ErrEncryptionKeyMismatch
//     （不然会把错的密钥钉进去）；解得开或没有加密凭据 ⇒ 用当前密钥写入校验值。
//     只有部分解不开的照常（与此前一样，读取时按未填写处理）
func CheckEncryptionKey(ctx context.Context, db *database.DB, dialect database.Dialect) (KeyCheckResult, error) {
	if secretsKeyring == nil {
		return KeyCheckResult{}, database.ErrEncryptionUnavailable
	}
	setting, err := db.Settings.Get(ctx, keyCheckSettingKey)
	if err != nil {
		return KeyCheckResult{}, fmt.Errorf("读取加密密钥校验值: %w", err)
	}
	if setting != nil {
		return verifyKeyCheck(ctx, db, setting)
	}

	decryptable, undecryptable, err := probeStoredSecrets(ctx, db, dialect)
	if err != nil {
		return KeyCheckResult{}, fmt.Errorf("试解已存的加密凭据: %w", err)
	}
	if undecryptable > 0 && decryptable == 0 {
		return KeyCheckResult{}, fmt.Errorf("%w：库里 %d 条加密凭据用 MASTER_ENCRYPTION_KEY 与 MASTER_ENCRYPTION_PREVIOUS_KEYS 都解不开。"+
			"换密钥时把原来的密钥放进 MASTER_ENCRYPTION_PREVIOUS_KEYS；还原备份时用备份那时的密钥",
			database.ErrEncryptionKeyMismatch, undecryptable)
	}
	if err := writeKeyCheck(ctx, db); err != nil {
		return KeyCheckResult{}, err
	}
	return KeyCheckResult{Outcome: KeyCheckCreated, Probed: decryptable + undecryptable}, nil
}

// verifyKeyCheck 解库里的校验值
func verifyKeyCheck(ctx context.Context, db *database.DB, setting *database.Setting) (KeyCheckResult, error) {
	var sealed string
	if err := json.Unmarshal([]byte(setting.Value), &sealed); err != nil {
		return KeyCheckResult{}, fmt.Errorf("加密密钥校验值格式不对（settings.%s）: %w", keyCheckSettingKey, err)
	}
	plaintext, used, err := secretsKeyring.DecryptWithKeyInfo(sealed)
	if err != nil {
		return KeyCheckResult{}, fmt.Errorf("%w：库里的校验值用 MASTER_ENCRYPTION_KEY 与 MASTER_ENCRYPTION_PREVIOUS_KEYS 都解不开。"+
			"换密钥时把原来的密钥放进 MASTER_ENCRYPTION_PREVIOUS_KEYS；还原备份时用备份那时的密钥",
			database.ErrEncryptionKeyMismatch)
	}
	if used == crypto.KeyUsedNone || plaintext != keyCheckPlaintext {
		// 不是加密的值，或解出来不是约定的明文：校验值被改过，核对不了
		return KeyCheckResult{}, fmt.Errorf("%w：库里的校验值（settings.%s）被改过，核对不了", database.ErrEncryptionKeyMismatch, keyCheckSettingKey)
	}
	if used == crypto.KeyUsedPrimary {
		return KeyCheckResult{Outcome: KeyCheckMatched}, nil
	}
	if err := writeKeyCheck(ctx, db); err != nil {
		return KeyCheckResult{}, err
	}
	return KeyCheckResult{Outcome: KeyCheckRotated}, nil
}

// writeKeyCheck 用当前密钥加密校验值并写库
func writeKeyCheck(ctx context.Context, db *database.DB) error {
	sealed, err := secretsKeyring.Encrypt(keyCheckPlaintext)
	if err != nil {
		return fmt.Errorf("加密校验值: %w", err)
	}
	value, err := json.Marshal(sealed)
	if err != nil {
		return err
	}
	if err := db.Settings.Set(ctx, &database.Setting{
		Key:         keyCheckSettingKey,
		Value:       string(value),
		Description: "凭据加密密钥的校验值：启动时用配置的密钥核对，⛔ 不要手改",
	}); err != nil {
		return fmt.Errorf("写入加密密钥校验值: %w", err)
	}
	return nil
}

// probeStoredSecrets 已存的加密凭据（三个存储里带 enc: 前缀的值）用密钥环解得开、解不开的各几条；空值与历史明文不算
func probeStoredSecrets(ctx context.Context, db *database.DB, dialect database.Dialect) (decryptable, undecryptable int, err error) {
	var values []string
	providers, err := loadRawAIProviders(ctx, db.Conn, dialect)
	if err != nil {
		return 0, 0, err
	}
	for _, p := range providers {
		values = append(values, p.APIKey)
	}
	smtp, _, found, err := loadRawNotifySMTP(ctx, db.Conn, dialect)
	if err != nil {
		return 0, 0, err
	}
	if found {
		values = append(values, smtp)
	}
	receivers, err := loadRawNotifyReceivers(ctx, db.Conn, dialect)
	if err != nil {
		return 0, 0, err
	}
	for _, r := range receivers {
		values = append(values, r.config)
	}

	for _, v := range values {
		_, used, err := secretsKeyring.DecryptWithKeyInfo(v)
		switch {
		case err != nil:
			undecryptable++
		case used != crypto.KeyUsedNone:
			decryptable++
		}
	}
	return decryptable, undecryptable, nil
}
