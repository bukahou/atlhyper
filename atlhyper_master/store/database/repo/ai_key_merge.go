package repo

import (
	"context"
	"fmt"
	"strings"

	"AtlHyper/atlhyper_master/store/database"
)

// aiKeyMergePending settings 里的记号：第 105 版把每个模型的密钥各搬成一条，还没把相同的合成一条
const aiKeyMergePending = "ai_keys.merge_pending"

// MergeSameAIKeys 升级到第 105 版后的第一次启动：同厂商、同地址、同一把密钥（都没有密钥的也算）的合成一条，
// 用着它们的模型改指着留下的那条（编号最小的）；解不开的各留各的。一个事务，合完记号随之删掉，之后再启动什么都不做。
// 返回少了几条。要在 CheckEncryptionKey 之后调用：密钥不对时一条都解不开
func MergeSameAIKeys(ctx context.Context, db *database.DB, dialect database.Dialect) (int, error) {
	if secretsKeyring == nil {
		return 0, database.ErrEncryptionUnavailable
	}
	pending, err := db.Settings.Get(ctx, aiKeyMergePending)
	if err != nil {
		return 0, fmt.Errorf("读取模型密钥合没合过: %w", err)
	}
	if pending == nil {
		return 0, nil
	}
	keys, err := loadRawAIKeys(ctx, db.Conn, dialect)
	if err != nil {
		return 0, fmt.Errorf("读取模型密钥: %w", err)
	}
	type identity struct{ provider, address, secret string }
	kept := map[identity]int64{}
	var statements []func() (string, []any)
	merged := 0
	for _, k := range keys { // 按编号从小到大
		secret, _, err := secretsKeyring.DecryptWithKeyInfo(k.APIKey)
		if err != nil {
			continue
		}
		same := identity{k.Provider, strings.TrimRight(strings.TrimSpace(k.BaseURL), "/"), secret}
		into, seen := kept[same]
		if !seen {
			kept[same] = k.ID
			continue
		}
		from := k.ID
		statements = append(statements,
			func() (string, []any) { return dialect.AIProvider().MoveKey(from, into) },
			func() (string, []any) { return dialect.AIKey().DeleteUnused(from) })
		merged++
	}
	statements = append(statements, func() (string, []any) { return dialect.Settings().Delete(aiKeyMergePending) })
	if err := execStatementsInTx(ctx, db.Conn, statements); err != nil {
		return 0, fmt.Errorf("合并相同的模型密钥: %w", err)
	}
	return merged, nil
}
