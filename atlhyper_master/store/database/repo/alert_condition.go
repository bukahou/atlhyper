package repo

import (
	"context"
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

type alertConditionRepo struct {
	db      *sql.DB
	dialect database.AlertConditionDialect
}

func newAlertConditionRepo(db *sql.DB, dialect database.AlertConditionDialect) *alertConditionRepo {
	return &alertConditionRepo{db: db, dialect: dialect}
}

func (r *alertConditionRepo) List(ctx context.Context, clusterID string) ([]*database.AlertCondition, error) {
	q, args := r.dialect.SelectAll(clusterID)
	return r.query(ctx, q, args)
}

func (r *alertConditionRepo) Get(ctx context.Context, id string) (*database.AlertCondition, error) {
	q, args := r.dialect.SelectByID(id)
	list, err := r.query(ctx, q, args)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

func (r *alertConditionRepo) Count(ctx context.Context, clusterID string) (int, error) {
	q, args := r.dialect.Count(clusterID)
	var n int
	err := r.db.QueryRowContext(ctx, q, args...).Scan(&n)
	return n, err
}

func (r *alertConditionRepo) Create(ctx context.Context, c *database.AlertCondition) error {
	q, args := r.dialect.Insert(c)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

func (r *alertConditionRepo) Update(ctx context.Context, c *database.AlertCondition) (bool, error) {
	q, args := r.dialect.Update(c)
	return r.exec(ctx, q, args)
}

func (r *alertConditionRepo) Delete(ctx context.Context, id string) (bool, error) {
	q, args := r.dialect.Delete(id)
	return r.exec(ctx, q, args)
}

func (r *alertConditionRepo) exec(ctx context.Context, q string, args []any) (bool, error) {
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (r *alertConditionRepo) query(ctx context.Context, q string, args []any) ([]*database.AlertCondition, error) {
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*database.AlertCondition
	for rows.Next() {
		c, err := r.dialect.ScanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *alertConditionRepo) ListProgress(ctx context.Context) ([]*database.AlertConditionProgress, error) {
	q, args := r.dialect.SelectProgress()
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*database.AlertConditionProgress
	for rows.Next() {
		p, err := r.dialect.ScanProgress(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *alertConditionRepo) ReplaceProgress(ctx context.Context, list []*database.AlertConditionProgress) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // 提交后再回滚无效果
	q, args := r.dialect.DeleteAllProgress()
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return err
	}
	for _, p := range list {
		q, args, err := r.dialect.InsertProgress(p)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

var _ database.AlertConditionRepository = (*alertConditionRepo)(nil)
