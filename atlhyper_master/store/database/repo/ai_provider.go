// AI Provider Repository 实现
package repo

import (
	"context"
	"database/sql"
	"encoding/json"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
)

var log = logger.Module("AIProvider")

type aiProviderRepo struct {
	db      *sql.DB
	dialect database.AIProviderDialect
}

func newAIProviderRepo(db *sql.DB, dialect database.AIProviderDialect) *aiProviderRepo {
	return &aiProviderRepo{db: db, dialect: dialect}
}

func (r *aiProviderRepo) Create(ctx context.Context, p *database.AIProvider) error {
	query, args := r.dialect.Insert(p)
	result, err := r.db.ExecContext(ctx, query, args...)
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

func (r *aiProviderRepo) Update(ctx context.Context, p *database.AIProvider) error {
	query, args := r.dialect.Update(p)
	_, err := r.db.ExecContext(ctx, query, args...)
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
