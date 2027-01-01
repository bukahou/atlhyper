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
	return queryRows(ctx, r.db, perRow(r.dialect.ScanRow), q, args...)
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
	return execAffected(ctx, r.db, q, args...)
}

func (r *tracedServiceWorkloadRepo) ListKnownEnvs(ctx context.Context) ([]database.KnownServiceEnv, error) {
	q, args := r.dialect.SelectKnownEnvs()
	return queryRows(ctx, r.db, perRow(r.dialect.ScanKnownEnv), q, args...)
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
	return execAffected(ctx, r.db, q, args...)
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
