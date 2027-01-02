package repo

import (
	"context"
	"database/sql"
	"fmt"

	"AtlHyper/atlhyper_master/store/database"
)

type aiKeyRepo struct {
	db      *sql.DB
	dialect database.AIKeyDialect
	turns   database.WriteTurnDialect
}

func newAIKeyRepo(db *sql.DB, dialect database.AIKeyDialect, turns database.WriteTurnDialect) *aiKeyRepo {
	return &aiKeyRepo{db: db, dialect: dialect, turns: turns}
}

func (r *aiKeyRepo) Create(ctx context.Context, k *database.AIKey) error {
	sealed, err := sealedCopy(k)
	if err != nil {
		return err
	}
	query, args := r.dialect.Insert(sealed)
	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	k.ID, err = result.LastInsertId()
	return err
}

func (r *aiKeyRepo) Replace(ctx context.Context, k *database.AIKey) error {
	sealed, err := sealedCopy(k)
	if err != nil {
		return err
	}
	query, args := r.dialect.Replace(sealed)
	_, err = r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *aiKeyRepo) UpdateKeepingSecret(ctx context.Context, k, from *database.AIKey) (bool, error) {
	query, args := r.dialect.UpdateKeepingSecret(k, from)
	return execChanged(ctx, r.db, query, args...)
}

// DeleteUnused 与接模型、给模型换密钥排在一起（见 aiProviderRepo.writeUsingKey）：看的时候没有人用、删掉时刚被用上的不会有
func (r *aiKeyRepo) DeleteUnused(ctx context.Context, id int64) (bool, error) {
	return oneAtATimeWith(ctx, r.db, r.turns, turnAIKeys, func(tx *sql.Tx) (bool, bool, error) {
		query, args := r.dialect.DeleteUnused(id)
		deleted, err := execChanged(ctx, tx, query, args...)
		return deleted, err == nil, err
	})
}

func (r *aiKeyRepo) GetByID(ctx context.Context, id int64) (*database.AIKey, error) {
	query, args := r.dialect.SelectByID(id)
	keys, err := r.read(ctx, query, args)
	if err != nil || len(keys) == 0 {
		return nil, err
	}
	return keys[0], nil
}

func (r *aiKeyRepo) List(ctx context.Context) ([]*database.AIKey, error) {
	query, args := r.dialect.SelectAll()
	return r.read(ctx, query, args)
}

func (r *aiKeyRepo) read(ctx context.Context, query string, args []any) ([]*database.AIKey, error) {
	keys, err := queryRowsOrNil(ctx, r.db, r.dialect.ScanRow, query, args...)
	for _, k := range keys {
		k.APIKey, k.Unreadable = openAPIKey(k.APIKey, "key", k.ID)
	}
	return keys, err
}

// loadRawAIKeys 全部模型密钥，密钥列是原样的密文
func loadRawAIKeys(ctx context.Context, conn *sql.DB, dialect database.Dialect) ([]*database.AIKey, error) {
	query, args := dialect.AIKey().SelectAll()
	return queryRowsOrNil(ctx, conn, dialect.AIKey().ScanRow, query, args...)
}

var _ database.AIKeyRepository = (*aiKeyRepo)(nil)

// sealedCopy 要落库的那一份：密钥换成密文（不动传进来的）。没有加密器时拒绝（宁可拒绝，也不存明文）
func sealedCopy(k *database.AIKey) (*database.AIKey, error) {
	sealed := *k
	if k.APIKey == "" {
		return &sealed, nil
	}
	if secretsKeyring == nil {
		return nil, database.ErrEncryptionUnavailable
	}
	var err error
	if sealed.APIKey, err = secretsKeyring.Encrypt(k.APIKey); err != nil {
		return nil, fmt.Errorf("加密 API Key 失败: %w", err)
	}
	return &sealed, nil
}

// openAPIKey 读出后解密。解不开（加密密钥换过、数据损坏）时为空、unreadable = true，按没有填 API Key 处理：
// 调用会因缺少 API Key 失败并在设置页留下错误，管理员重新填写即可；⛔ 不把密文当 API Key 发给模型厂商
func openAPIKey(stored, what string, id int64) (plain string, unreadable bool) {
	if stored == "" {
		return "", false
	}
	if secretsKeyring == nil {
		log.Error("没有加密器，无法读取 API Key", what, id)
		return "", true
	}
	plain, err := secretsKeyring.Decrypt(stored)
	if err != nil {
		log.Error("API Key 无法解密，按未填写处理（请在 AI 设置中重新填写）", what, id)
		return "", true
	}
	return plain, false
}
