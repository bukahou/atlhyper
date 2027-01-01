// atlhyper_master_v2/database/repo/key_check.go
// 启动时核对配置的凭据加密密钥与库是否匹配
package repo

import (
	"context"
	"encoding/json"
	"fmt"

	"AtlHyper/atlhyper_master/store/database"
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

// KeyCheckDiscarded 密钥与库不匹配，按 KeyCheckOptions.DiscardUndecryptable 清掉了解不开的凭据、用当前密钥重写了校验值
const KeyCheckDiscarded KeyCheckOutcome = "discarded"

// KeyCheckResult 核对结果；Probed 为写入校验值前试解的已存加密凭据条数（只在 created 时有）；
// Discarded 为各存储清掉的条数（只在 discarded 时有，三个存储都列出）
type KeyCheckResult struct {
	Outcome   KeyCheckOutcome
	Probed    int
	Discarded map[string]int
}

// KeyCheckOptions 核对时的显式放宽
type KeyCheckOptions struct {
	// DiscardUndecryptable 密钥丢了时用（MASTER_ENCRYPTION_DISCARD_UNDECRYPTABLE）：等于这一次不匹配的指纹（KeyMismatchError.Fingerprint）时，
	// 清掉解不开的凭据、用当前密钥重写校验值；空或对不上 ⇒ 照旧不匹配即失败
	DiscardUndecryptable string
}

// CheckEncryptionKey 核对配置的加密密钥（当前密钥 + 只用于解密的旧密钥）与库是否匹配，必须在 RekeyStoredSecrets 之前调用：
// 密钥错时重新加密会把旧密钥时代的凭据改用错的密钥加密。
//
//   - 库里有校验值：解不开或被改过 ⇒ 不匹配；用旧密钥解开 ⇒ 改用当前密钥重写
//   - 库里没有校验值：先拿已存的加密凭据试解，有加密凭据而一条都解不开 ⇒ 不匹配
//     （不然会把错的密钥钉进去）；解得开或没有加密凭据 ⇒ 用当前密钥写入校验值。
//     只有部分解不开的照常（与此前一样，读取时按未填写处理）
//
// 不匹配时返回 *KeyMismatchError（errors.Is 认得出 database.ErrEncryptionKeyMismatch），带这一次的指纹；
// opts.DiscardUndecryptable 等于它时改为清掉解不开的凭据（见 key_discard.go）
func CheckEncryptionKey(ctx context.Context, db *database.DB, dialect database.Dialect, opts KeyCheckOptions) (KeyCheckResult, error) {
	if secretsKeyring == nil {
		return KeyCheckResult{}, database.ErrEncryptionUnavailable
	}
	setting, err := db.Settings.Get(ctx, keyCheckSettingKey)
	if err != nil {
		return KeyCheckResult{}, fmt.Errorf("读取加密密钥校验值: %w", err)
	}
	secrets, err := loadStoredSecrets(ctx, db, dialect)
	if err != nil {
		return KeyCheckResult{}, fmt.Errorf("试解已存的加密凭据: %w", err)
	}
	decryptable, undecryptable := classifyStoredSecrets(secrets)

	if setting != nil {
		result, reason, err := verifyKeyCheck(ctx, db, setting)
		if err != nil || reason == 0 {
			return result, err
		}
		return resolveMismatch(ctx, db, dialect, opts, reason, setting.Value, undecryptable)
	}
	if len(undecryptable) > 0 && decryptable == 0 {
		return resolveMismatch(ctx, db, dialect, opts, mismatchLegacy, "", undecryptable)
	}
	if err := writeKeyCheck(ctx, db); err != nil {
		return KeyCheckResult{}, err
	}
	return KeyCheckResult{Outcome: KeyCheckCreated, Probed: decryptable + len(undecryptable)}, nil
}

// verifyKeyCheck 解库里的校验值；reason 不为 0 即不匹配
func verifyKeyCheck(ctx context.Context, db *database.DB, setting *database.Setting) (KeyCheckResult, keyMismatchReason, error) {
	var sealed string
	if err := json.Unmarshal([]byte(setting.Value), &sealed); err != nil {
		return KeyCheckResult{}, mismatchTampered, nil
	}
	plaintext, used, err := secretsKeyring.DecryptWithKeyInfo(sealed)
	if err != nil {
		return KeyCheckResult{}, mismatchCheckValue, nil
	}
	if used == crypto.KeyUsedNone || plaintext != keyCheckPlaintext {
		// 不是加密的值，或解出来不是约定的明文：校验值被改过，核对不了
		return KeyCheckResult{}, mismatchTampered, nil
	}
	if used == crypto.KeyUsedPrimary {
		return KeyCheckResult{Outcome: KeyCheckMatched}, 0, nil
	}
	if err := writeKeyCheck(ctx, db); err != nil {
		return KeyCheckResult{}, 0, err
	}
	return KeyCheckResult{Outcome: KeyCheckRotated}, 0, nil
}

// newKeyCheckSetting 用当前密钥加密校验值，组成要写进 settings 的一行
func newKeyCheckSetting() (*database.Setting, error) {
	sealed, err := secretsKeyring.Encrypt(keyCheckPlaintext)
	if err != nil {
		return nil, fmt.Errorf("加密校验值: %w", err)
	}
	value, err := json.Marshal(sealed)
	if err != nil {
		return nil, err
	}
	return &database.Setting{
		Key:         keyCheckSettingKey,
		Value:       string(value),
		Description: "凭据加密密钥的校验值：启动时用配置的密钥核对，⛔ 不要手改",
	}, nil
}

// writeKeyCheck 用当前密钥加密校验值并写库
func writeKeyCheck(ctx context.Context, db *database.DB) error {
	setting, err := newKeyCheckSetting()
	if err != nil {
		return err
	}
	if err := db.Settings.Set(ctx, setting); err != nil {
		return fmt.Errorf("写入加密密钥校验值: %w", err)
	}
	return nil
}
