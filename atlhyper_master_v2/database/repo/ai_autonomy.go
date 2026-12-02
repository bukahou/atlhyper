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

// SaveWithTriggerMode 见接口：只改触发方式这一列，不整行覆盖（用量计数在并发累加）
func (r *aiAutonomyRepo) SaveWithTriggerMode(ctx context.Context, a *database.AIAutonomy, role, mode string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if mode != "" {
		q, args := r.dialect.SetTriggerMode(role, mode, a.UpdatedAt)
		res, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return database.ErrAIRoleBudgetMissing
		}
	}
	q, args := r.dialect.Upsert(a)
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return err
	}
	return tx.Commit()
}

var _ database.AIAutonomyRepository = (*aiAutonomyRepo)(nil)
