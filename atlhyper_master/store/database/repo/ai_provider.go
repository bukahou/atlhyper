// AI Provider Repository 实现
package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
)

var log = logger.Module("AIProvider")

type aiProviderRepo struct {
	db      *sql.DB
	dialect database.AIProviderDialect
	keys    database.AIKeyDialect
	turns   database.WriteTurnDialect
}

func newAIProviderRepo(db *sql.DB, dialect database.AIProviderDialect, keys database.AIKeyDialect, turns database.WriteTurnDialect) *aiProviderRepo {
	return &aiProviderRepo{db: db, dialect: dialect, keys: keys, turns: turns}
}

func (r *aiProviderRepo) Create(ctx context.Context, p *database.AIProvider) error {
	query, args := r.dialect.Insert(p)
	result, err := r.writeUsingKey(ctx, p.KeyID, query, args)
	if err != nil {
		return err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return err
	}
	p.ID = id
	return nil
}

// writeUsingKey 写下一个用 keyID 这把密钥的模型；密钥已经没有了（选好之后刚被删掉）时不写，返回 ErrAIKeyGone。
// 与删密钥排在一起：先写进去的那个，后一个看得到
func (r *aiProviderRepo) writeUsingKey(ctx context.Context, keyID int64, query string, args []any) (sql.Result, error) {
	return oneAtATimeWith(ctx, r.db, r.turns, turnAIKeys, func(tx *sql.Tx) (sql.Result, bool, error) {
		byID, idArgs := r.keys.SelectByID(keyID)
		there, err := hasRow(ctx, tx, byID, idArgs...)
		if err != nil {
			return nil, false, fmt.Errorf("看要用的密钥还在不在: %w", err)
		}
		if !there {
			return nil, false, database.ErrAIKeyGone
		}
		written, err := tx.ExecContext(ctx, query, args...)
		return written, err == nil, err
	})
}

func (r *aiProviderRepo) Update(ctx context.Context, p *database.AIProvider) error {
	query, args := r.dialect.Update(p)
	_, err := r.writeUsingKey(ctx, p.KeyID, query, args)
	return err
}

func (r *aiProviderRepo) Delete(ctx context.Context, id int64) error {
	query, args := r.dialect.Delete(id)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *aiProviderRepo) GetByID(ctx context.Context, id int64) (*database.AIProvider, error) {
	query, args := r.dialect.SelectByID(id)
	return queryRowOrNil(ctx, r.db, r.scanDecrypted, query, args...)
}

func (r *aiProviderRepo) List(ctx context.Context) ([]*database.AIProvider, error) {
	query, args := r.dialect.SelectAll()
	return queryRowsOrNil(ctx, r.db, r.scanDecrypted, query, args...)
}

func (r *aiProviderRepo) scanDecrypted(rows *sql.Rows) (*database.AIProvider, error) {
	p, err := r.dialect.ScanRow(rows)
	if err == nil {
		decryptAPIKey(p)
	}
	return p, err
}

func (r *aiProviderRepo) UpdateRoles(ctx context.Context, id int64, roles []string) error {
	rolesJSON := "[]"
	if len(roles) > 0 {
		b, _ := json.Marshal(roles)
		rolesJSON = string(b)
	}
	query, args := r.dialect.UpdateRoles(id, rolesJSON)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *aiProviderRepo) IncrementUsage(ctx context.Context, id int64, requests, tokens int64, cost float64) error {
	query, args := r.dialect.IncrementUsage(id, requests, tokens, cost)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *aiProviderRepo) UpdateStatus(ctx context.Context, id int64, status, errorMsg string) error {
	query, args := r.dialect.UpdateStatus(id, status, errorMsg)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

var _ database.AIProviderRepository = (*aiProviderRepo)(nil)

// decryptAPIKey 它用的那把密钥，读出后解密
func decryptAPIKey(p *database.AIProvider) {
	p.APIKey, p.KeyUnreadable = openAPIKey(p.APIKey, "provider", p.ID)
}
