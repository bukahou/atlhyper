// atlhyper_master_v2/database/repo/rekey.go
// 换加密密钥后，把已存的凭据改用当前密钥重新加密
package repo

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/common/crypto"
)

// RekeyCounts 一个存储里重新加密的结果
type RekeyCounts struct {
	Rotated       int // 用旧密钥加密的，已改用当前密钥
	Plaintext     int // 历史明文（无 enc: 前缀），已加密
	Undecryptable int // 哪把密钥都解不开，原样保留（读取时按未填写处理）
}

// RekeyStoredSecrets 把用旧密钥加密的、以及历史明文的凭据改用当前密钥重新加密（每个存储一个事务）。
//
// 它跟着运行时的密钥配置走：换了 MASTER_ENCRYPTION_KEY 后的第一次启动做完，之后再跑什么都不写，
// 所以每次启动都调用，而不是写成只执行一次的迁移。三张表各只有几行，代价可以忽略。
func RekeyStoredSecrets(ctx context.Context, db *database.DB, dialect database.Dialect) (map[string]RekeyCounts, error) {
	if secretsKeyring == nil {
		return nil, database.ErrEncryptionUnavailable
	}
	stores := []struct {
		name  string
		rekey func(context.Context, *sql.DB, database.Dialect) (RekeyCounts, error)
	}{
		{StoreAIProviders, rekeyAIProviders},
		{StoreNotifySMTP, rekeyNotifySMTP},
		{StoreNotifyReceivers, rekeyNotifyReceivers},
	}
	report := make(map[string]RekeyCounts, len(stores))
	for _, store := range stores {
		counts, err := store.rekey(ctx, db.Conn, dialect)
		if err != nil {
			return report, fmt.Errorf("重新加密 %s: %w", store.name, err)
		}
		report[store.name] = counts
	}
	return report, nil
}

// resealIfNeeded 已存的值若是旧密钥加密的或历史明文，返回当前密钥加密的新密文；解不开的只计数、不改
func resealIfNeeded(stored string, counts *RekeyCounts) (sealed string, changed bool, err error) {
	if stored == "" {
		return "", false, nil
	}
	plaintext, used, err := secretsKeyring.DecryptWithKeyInfo(stored)
	if err != nil {
		counts.Undecryptable++
		return "", false, nil
	}
	switch used {
	case crypto.KeyUsedPrevious:
		counts.Rotated++
	case crypto.KeyUsedNone:
		counts.Plaintext++
	default:
		return "", false, nil
	}
	sealed, err = secretsKeyring.Encrypt(plaintext)
	if err != nil {
		return "", false, err
	}
	return sealed, true, nil
}

// execStatementsInTx 在一个事务里执行一组语句；没有语句时不开事务
func execStatementsInTx(ctx context.Context, conn *sql.DB, statements []func() (string, []any)) error {
	if len(statements) == 0 {
		return nil
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // 提交成功后 Rollback 是空操作
	for _, statement := range statements {
		query, args := statement()
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// loadRawAIProviders 全部模型服务（含已删除的），API Key 是原样的密文：仓库的读取方法会先解密，这里要看密文本身
func loadRawAIProviders(ctx context.Context, conn *sql.DB, dialect database.Dialect) ([]*database.AIProvider, error) {
	d := dialect.AIProvider()
	query, args := d.SelectAllIncludingDeleted()
	rows, err := conn.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	var providers []*database.AIProvider
	for rows.Next() {
		p, err := d.ScanRow(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		providers = append(providers, p)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return providers, rows.Err()
}

func rekeyAIProviders(ctx context.Context, conn *sql.DB, dialect database.Dialect) (RekeyCounts, error) {
	d := dialect.AIProvider()
	providers, err := loadRawAIProviders(ctx, conn, dialect)
	if err != nil {
		return RekeyCounts{}, err
	}

	var counts RekeyCounts
	var statements []func() (string, []any)
	for _, p := range providers {
		sealed, changed, err := resealIfNeeded(p.APIKey, &counts)
		if err != nil {
			return counts, err
		}
		if changed {
			id := p.ID
			statements = append(statements, func() (string, []any) { return d.UpdateAPIKey(id, sealed) })
		}
	}
	return counts, execStatementsInTx(ctx, conn, statements)
}

// loadRawNotifySMTP 发件配置的原样密文（没有配置时 found=false）
func loadRawNotifySMTP(ctx context.Context, conn *sql.DB, dialect database.Dialect) (stored string, updatedAt time.Time, found bool, err error) {
	d := dialect.NotifySMTP()
	query, args := d.Select()
	rows, err := conn.QueryContext(ctx, query, args...)
	if err != nil {
		return "", time.Time{}, false, err
	}
	if rows.Next() {
		if stored, updatedAt, err = d.ScanRow(rows); err != nil {
			rows.Close()
			return "", time.Time{}, false, err
		}
		found = true
	}
	if err := rows.Close(); err != nil {
		return "", time.Time{}, false, err
	}
	if err := rows.Err(); err != nil {
		return "", time.Time{}, false, err
	}
	return stored, updatedAt, found, nil
}

func rekeyNotifySMTP(ctx context.Context, conn *sql.DB, dialect database.Dialect) (RekeyCounts, error) {
	d := dialect.NotifySMTP()
	stored, updatedAt, found, err := loadRawNotifySMTP(ctx, conn, dialect)
	if err != nil {
		return RekeyCounts{}, err
	}
	var counts RekeyCounts
	if !found {
		return counts, nil
	}
	sealed, changed, err := resealIfNeeded(stored, &counts)
	if err != nil || !changed {
		return counts, err
	}
	// 沿用原来的更新时间：重新加密不是一次设置变更
	return counts, execStatementsInTx(ctx, conn, []func() (string, []any){
		func() (string, []any) { return d.Upsert(sealed, updatedAt) },
	})
}

// storedReceiver 接收人与它原样的配置密文
type storedReceiver struct {
	receiver *database.NotifyReceiver
	config   string
}

// loadRawNotifyReceivers 全部接收人，配置是原样的密文
func loadRawNotifyReceivers(ctx context.Context, conn *sql.DB, dialect database.Dialect) ([]storedReceiver, error) {
	d := dialect.NotifyReceiver()
	query, args := d.SelectAll()
	rows, err := conn.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	var receivers []storedReceiver
	for rows.Next() {
		receiver, config, err := d.ScanRow(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		receivers = append(receivers, storedReceiver{receiver, config})
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return receivers, rows.Err()
}

func rekeyNotifyReceivers(ctx context.Context, conn *sql.DB, dialect database.Dialect) (RekeyCounts, error) {
	d := dialect.NotifyReceiver()
	receivers, err := loadRawNotifyReceivers(ctx, conn, dialect)
	if err != nil {
		return RekeyCounts{}, err
	}

	var counts RekeyCounts
	var statements []func() (string, []any)
	for _, r := range receivers {
		sealed, changed, err := resealIfNeeded(r.config, &counts)
		if err != nil {
			return counts, err
		}
		if changed {
			receiver := r.receiver
			// 沿用原来的更新时间：重新加密不是一次配置变更
			statements = append(statements, func() (string, []any) { return d.Update(receiver, sealed, receiver.UpdatedAt) })
		}
	}
	return counts, execStatementsInTx(ctx, conn, statements)
}
