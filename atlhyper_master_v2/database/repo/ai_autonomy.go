package repo

import (
	"context"
	"database/sql"
	"errors"

	"AtlHyper/atlhyper_master_v2/database"
)

type aiAutonomyRepo struct {
	db      *sql.DB
	dialect database.AIAutonomyDialect
}

func newAIAutonomyRepo(db *sql.DB, dialect database.AIAutonomyDialect) *aiAutonomyRepo {
	return &aiAutonomyRepo{db: db, dialect: dialect}
}

// Get 没有这一行时返回默认值（不生成方案、不自己执行、白名单空）
func (r *aiAutonomyRepo) Get(ctx context.Context) (*database.AIAutonomy, error) {
	q, args := r.dialect.Select()
	a, err := r.dialect.ScanRow(r.db.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return &database.AIAutonomy{AllowlistJSON: "[]"}, nil
	}
	return a, err
}

func (r *aiAutonomyRepo) Save(ctx context.Context, a *database.AIAutonomy) error {
	q, args := r.dialect.Upsert(a)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

var _ database.AIAutonomyRepository = (*aiAutonomyRepo)(nil)
