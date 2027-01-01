// SettingsRepository 实现
package repo

import (
	"context"
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

type settingsRepo struct {
	db      *sql.DB
	dialect database.SettingsDialect
}

func newSettingsRepo(db *sql.DB, dialect database.SettingsDialect) *settingsRepo {
	return &settingsRepo{db: db, dialect: dialect}
}

func (r *settingsRepo) Get(ctx context.Context, key string) (*database.Setting, error) {
	query, args := r.dialect.SelectByKey(key)
	return queryRowOrNil(ctx, r.db, r.dialect.ScanRow, query, args...)
}

func (r *settingsRepo) GetByPrefix(ctx context.Context, prefix string) ([]*database.Setting, error) {
	query, args := r.dialect.SelectByPrefix(prefix)
	return queryRowsOrNil(ctx, r.db, r.dialect.ScanRow, query, args...)
}

func (r *settingsRepo) Set(ctx context.Context, s *database.Setting) error {
	query, args := r.dialect.Upsert(s)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *settingsRepo) Delete(ctx context.Context, key string) error {
	query, args := r.dialect.Delete(key)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}
