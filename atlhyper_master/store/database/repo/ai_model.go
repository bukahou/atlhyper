// AI Provider Model Repository 実装
package repo

import (
	"context"
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

type aiProviderModelRepo struct {
	db      *sql.DB
	dialect database.AIProviderModelDialect
}

func newAIProviderModelRepo(db *sql.DB, dialect database.AIProviderModelDialect) *aiProviderModelRepo {
	return &aiProviderModelRepo{db: db, dialect: dialect}
}

func (r *aiProviderModelRepo) ListByProvider(ctx context.Context, provider string) ([]*database.AIProviderModel, error) {
	query, args := r.dialect.SelectByProvider(provider)
	return queryRowsOrNil(ctx, r.db, r.dialect.ScanRow, query, args...)
}

func (r *aiProviderModelRepo) ListAll(ctx context.Context) ([]*database.AIProviderModel, error) {
	query, args := r.dialect.SelectAll()
	return queryRowsOrNil(ctx, r.db, r.dialect.ScanRow, query, args...)
}

var _ database.AIProviderModelRepository = (*aiProviderModelRepo)(nil)
