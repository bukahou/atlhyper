// atlhyper_master_v2/database/repo/key_discard.go
// 加密密钥与库不匹配：报错带这一次的指纹；显式给出同一个指纹时清掉解不开的凭据、用当前密钥重写校验值
package repo

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/common/crypto"
)

// 存放加密凭据的三个存储（启动日志、核对结果、重新加密的结果里用）
const (
	StoreAIProviders     = "ai_providers"
	StoreNotifySMTP      = "notify_smtp"
	StoreNotifyReceivers = "notify_receivers"
)

// secretStores 三个存储与报错里的说法（顺序即报错、日志里的顺序）
var secretStores = []struct{ name, label string }{
	{StoreAIProviders, "模型 API Key"},
	{StoreNotifySMTP, "发件设置"},
	{StoreNotifyReceivers, "接收人配置"},
}

// discardEnv 显式放宽的配置项（config.EncryptionConfig.DiscardUndecryptable 的 env 名，报错里告诉人设哪个）
const discardEnv = "MASTER_ENCRYPTION_DISCARD_UNDECRYPTABLE"

// keyMismatchReason 哪一种不匹配
type keyMismatchReason int

const (
	mismatchCheckValue keyMismatchReason = iota + 1 // 校验值用配置的哪把密钥都解不开
	mismatchTampered                                // 校验值被改过（不是约定格式的密文，或明文不对）
	mismatchLegacy                                  // 没有校验值，已存的加密凭据一条都解不开
)

// KeyMismatchError 密钥与库不匹配（errors.Is(err, database.ErrEncryptionKeyMismatch) 为真）。
// Fingerprint 是这一次的指纹：库里的校验值与各条解不开的凭据一起算出，清掉之后校验值换成新的、指纹随之变，
// 所以开关留着也不会在以后的另一次不匹配上再清
type KeyMismatchError struct {
	reason           keyMismatchReason
	Fingerprint      string
	Undecryptable    map[string]int // 各存储解不开的条数（三个存储都列出）
	SwitchValueWrong bool           // 设了开关，但值不是这一次的指纹（什么都没清）
}

func (e *KeyMismatchError) Unwrap() error { return database.ErrEncryptionKeyMismatch }

func (e *KeyMismatchError) Error() string {
	var b strings.Builder
	b.WriteString(database.ErrEncryptionKeyMismatch.Error() + "：")
	switch e.reason {
	case mismatchTampered:
		fmt.Fprintf(&b, "库里的校验值（settings.%s）被改过，核对不了。", keyCheckSettingKey)
	case mismatchLegacy:
		fmt.Fprintf(&b, "库里 %d 条加密凭据用 MASTER_ENCRYPTION_KEY 与 MASTER_ENCRYPTION_PREVIOUS_KEYS 都解不开。", e.total())
	default:
		b.WriteString("库里的校验值用 MASTER_ENCRYPTION_KEY 与 MASTER_ENCRYPTION_PREVIOUS_KEYS 都解不开。")
	}
	b.WriteString("换密钥时把原来的密钥放进 MASTER_ENCRYPTION_PREVIOUS_KEYS；还原备份时用备份那时的密钥。")
	if e.SwitchValueWrong {
		fmt.Fprintf(&b, "%s 的值不是这一次的指纹，什么都没清。", discardEnv)
	}
	counts := make([]string, 0, len(secretStores))
	for _, s := range secretStores {
		counts = append(counts, fmt.Sprintf("%s %d 条", s.label, e.Undecryptable[s.name]))
	}
	fmt.Fprintf(&b, "原来的密钥确实找不回时，设 %s=%s 再启动：清掉解不开的凭据（%s，之后在界面上重新填写），"+
		"并用当前密钥重写校验值；这个值只对这一次有效，起来之后去掉",
		discardEnv, e.Fingerprint, strings.Join(counts, "、"))
	return b.String()
}

func (e *KeyMismatchError) total() int {
	n := 0
	for _, c := range e.Undecryptable {
		n += c
	}
	return n
}

// storedSecret 已存的一条凭据（原样的值）
type storedSecret struct {
	store    string
	id       int64
	value    string
	receiver *database.NotifyReceiver // 接收人的其余字段（清空配置时原样写回）
}

// loadStoredSecrets 三个存储里全部的凭据原样值，按（存储、编号）排好
func loadStoredSecrets(ctx context.Context, db *database.DB, dialect database.Dialect) ([]storedSecret, error) {
	var secrets []storedSecret
	providers, err := loadRawAIProviders(ctx, db.Conn, dialect)
	if err != nil {
		return nil, err
	}
	for _, p := range providers {
		secrets = append(secrets, storedSecret{store: StoreAIProviders, id: p.ID, value: p.APIKey})
	}
	smtp, _, found, err := loadRawNotifySMTP(ctx, db.Conn, dialect)
	if err != nil {
		return nil, err
	}
	if found {
		secrets = append(secrets, storedSecret{store: StoreNotifySMTP, id: 1, value: smtp})
	}
	receivers, err := loadRawNotifyReceivers(ctx, db.Conn, dialect)
	if err != nil {
		return nil, err
	}
	for _, r := range receivers {
		secrets = append(secrets, storedSecret{store: StoreNotifyReceivers, id: r.receiver.ID, value: r.config, receiver: r.receiver})
	}
	slices.SortFunc(secrets, func(a, b storedSecret) int {
		return cmp.Or(cmp.Compare(a.store, b.store), cmp.Compare(a.id, b.id))
	})
	return secrets, nil
}

// classifyStoredSecrets 用密钥环试解：解得开的条数与解不开的那些；空值与历史明文不算
func classifyStoredSecrets(secrets []storedSecret) (decryptable int, undecryptable []storedSecret) {
	for _, s := range secrets {
		_, used, err := secretsKeyring.DecryptWithKeyInfo(s.value)
		switch {
		case err != nil:
			undecryptable = append(undecryptable, s)
		case used != crypto.KeyUsedNone:
			decryptable++
		}
	}
	return decryptable, undecryptable
}

// discardFingerprint 这一次不匹配的指纹：库里的校验值（原样，没有时为空）与各条解不开的凭据（存储、编号、密文）
// 一起取 SHA-256，留前 16 位十六进制。只是绑定这一次的标识，⛔ 不含密钥，也推不出凭据
func discardFingerprint(rawKeyCheck string, undecryptable []storedSecret) string {
	h := sha256.New()
	fmt.Fprintf(h, "atlhyper-discard-undecryptable-v1\x00%s\x00", rawKeyCheck)
	for _, s := range undecryptable {
		fmt.Fprintf(h, "%s\x00%d\x00%s\x00", s.store, s.id, s.value)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// countByStore 各存储的条数（三个存储都列出）
func countByStore(secrets []storedSecret) map[string]int {
	counts := make(map[string]int, len(secretStores))
	for _, s := range secretStores {
		counts[s.name] = 0
	}
	for _, s := range secrets {
		counts[s.store]++
	}
	return counts
}

// resolveMismatch 不匹配：没设开关或值不是这一次的指纹 ⇒ 返回 *KeyMismatchError、什么都不动；对上 ⇒ 清掉
func resolveMismatch(ctx context.Context, db *database.DB, dialect database.Dialect, opts KeyCheckOptions,
	reason keyMismatchReason, rawKeyCheck string, undecryptable []storedSecret) (KeyCheckResult, error) {
	mismatch := &KeyMismatchError{reason: reason, Fingerprint: discardFingerprint(rawKeyCheck, undecryptable), Undecryptable: countByStore(undecryptable)}
	given := strings.TrimSpace(opts.DiscardUndecryptable)
	if given == "" {
		return KeyCheckResult{}, mismatch
	}
	if given != mismatch.Fingerprint {
		mismatch.SwitchValueWrong = true
		return KeyCheckResult{}, mismatch
	}
	if err := discardUndecryptable(ctx, db, dialect, undecryptable, time.Now()); err != nil {
		return KeyCheckResult{}, fmt.Errorf("清掉解不开的凭据: %w", err)
	}
	return KeyCheckResult{Outcome: KeyCheckDiscarded, Discarded: mismatch.Undecryptable}, nil
}

// discardUndecryptable 一个事务里：解不开的凭据清成空值（读取时按未填写 / 未配置；接收人的名字、类型、开关不动），
// 校验值用当前密钥重写
func discardUndecryptable(ctx context.Context, db *database.DB, dialect database.Dialect, undecryptable []storedSecret, now time.Time) error {
	setting, err := newKeyCheckSetting()
	if err != nil {
		return err
	}
	statements := make([]func() (string, []any), 0, len(undecryptable)+1)
	for _, s := range undecryptable {
		switch s.store {
		case StoreAIProviders:
			statements = append(statements, func() (string, []any) { return dialect.AIProvider().UpdateAPIKey(s.id, "") })
		case StoreNotifySMTP:
			statements = append(statements, func() (string, []any) { return dialect.NotifySMTP().Upsert("", now) })
		case StoreNotifyReceivers:
			statements = append(statements, func() (string, []any) { return dialect.NotifyReceiver().Update(s.receiver, "", now) })
		}
	}
	statements = append(statements, func() (string, []any) { return dialect.Settings().Upsert(setting) })
	return execStatementsInTx(ctx, db.Conn, statements)
}
