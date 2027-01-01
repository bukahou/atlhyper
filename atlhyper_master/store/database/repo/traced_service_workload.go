package repo

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type tracedServiceWorkloadRepo struct {
	db      *sql.DB
	dialect database.TracedServiceWorkloadDialect
}

func newTracedServiceWorkloadRepo(db *sql.DB, dialect database.TracedServiceWorkloadDialect) *tracedServiceWorkloadRepo {
	return &tracedServiceWorkloadRepo{db: db, dialect: dialect}
}

func (r *tracedServiceWorkloadRepo) ListAll(ctx context.Context) ([]database.TracedServiceWorkload, error) {
	q, args := r.dialect.SelectAll()
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []database.TracedServiceWorkload{}
	for rows.Next() {
		w, err := r.dialect.ScanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (r *tracedServiceWorkloadRepo) Upsert(ctx context.Context, rows []database.TracedServiceWorkload) error {
	if len(rows) == 0 {
		return nil
	}
	return r.inTx(ctx, func(tx *sql.Tx) error {
		for _, w := range rows {
			q, args := r.dialect.Upsert(w)
			if _, err := tx.ExecContext(ctx, q, args...); err != nil {
				return fmt.Errorf("写服务名对应 %s/%s/%s: %w", w.ClusterID, w.Namespace, w.Service, err)
			}
		}
		return nil
	})
}

func (r *tracedServiceWorkloadRepo) Delete(ctx context.Context, keys []database.TracedServiceWorkloadKey) error {
	if len(keys) == 0 {
		return nil
	}
	return r.inTx(ctx, func(tx *sql.Tx) error {
		for _, k := range keys {
			q, args := r.dialect.Delete(k)
			if _, err := tx.ExecContext(ctx, q, args...); err != nil {
				return fmt.Errorf("删服务名对应 %s/%s/%s: %w", k.ClusterID, k.Namespace, k.Service, err)
			}
		}
		return nil
	})
}

func (r *tracedServiceWorkloadRepo) DeleteConfirmedBefore(ctx context.Context, before time.Time) (int64, error) {
	q, args := r.dialect.DeleteConfirmedBefore(before)
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *tracedServiceWorkloadRepo) ListKnownEnvs(ctx context.Context) ([]database.KnownServiceEnv, error) {
	q, args := r.dialect.SelectKnownEnvs()
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []database.KnownServiceEnv{}
	for rows.Next() {
		k, err := r.dialect.ScanKnownEnv(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (r *tracedServiceWorkloadRepo) UpsertKnownEnvs(ctx context.Context, rows []database.KnownServiceEnv) error {
	if len(rows) == 0 {
		return nil
	}
	return r.inTx(ctx, func(tx *sql.Tx) error {
		for _, k := range rows {
			q, args := r.dialect.UpsertKnownEnv(k)
			if _, err := tx.ExecContext(ctx, q, args...); err != nil {
				return fmt.Errorf("写见过的服务环境 %s/%s/%s: %w", k.ClusterID, k.Namespace, k.Service, err)
			}
		}
		return nil
	})
}

func (r *tracedServiceWorkloadRepo) DeleteKnownEnvsSeenBefore(ctx context.Context, before time.Time) (int64, error) {
	q, args := r.dialect.DeleteKnownEnvsSeenBefore(before)
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// inTx 在一个事务里执行；fn 出错时回滚（提交之后的回滚是空操作）
func (r *tracedServiceWorkloadRepo) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

var _ database.TracedServiceWorkloadRepository = (*tracedServiceWorkloadRepo)(nil)
