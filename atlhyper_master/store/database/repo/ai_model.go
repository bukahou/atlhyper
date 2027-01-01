// atlhyper_master_v2/database/repo/ai_model.go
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
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var models []*database.AIProviderModel
	for rows.Next() {
		m, err := r.dialect.ScanRow(rows)
		if err != nil {
			return nil, err
		}
		models = append(models, m)
	}
	return models, nil
}

func (r *aiProviderModelRepo) ListAll(ctx context.Context) ([]*database.AIProviderModel, error) {
	query, args := r.dialect.SelectAll()
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var models []*database.AIProviderModel
	for rows.Next() {
		m, err := r.dialect.ScanRow(rows)
		if err != nil {
			return nil, err
		}
		models = append(models, m)
	}
	return models, nil
}

var _ database.AIProviderModelRepository = (*aiProviderModelRepo)(nil)
