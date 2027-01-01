package repo

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type codeLocateRepo struct {
	db      *sql.DB
	dialect database.CodeLocateDialect
}

func newCodeLocateRepo(db *sql.DB, dialect database.CodeLocateDialect) *codeLocateRepo {
	return &codeLocateRepo{db: db, dialect: dialect}
}

func (r *codeLocateRepo) ListImageMeta(ctx context.Context) ([]database.ImageMeta, error) {
	q, args := r.dialect.SelectImageMeta()
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []database.ImageMeta{}
	for rows.Next() {
		m, err := r.dialect.ScanImageMeta(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *codeLocateRepo) UpsertImageMeta(ctx context.Context, m database.ImageMeta) error {
	q, args := r.dialect.UpsertImageMeta(m)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

func (r *codeLocateRepo) UpsertWorkloadRevisions(ctx context.Context, rows []database.WorkloadRevision) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // 提交之后的回滚是空操作
	for _, w := range rows {
		q, args := r.dialect.UpsertWorkloadRevision(w)
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return fmt.Errorf("写版本历史 %s/%s/%s/%s: %w", w.ClusterID, w.K8sNamespace, w.Workload, w.Container, err)
		}
	}
	return tx.Commit()
}

func (r *codeLocateRepo) ListWorkloadRevisions(ctx context.Context, clusterID, k8sNamespace, kind, workload string, limit int) ([]database.WorkloadRevision, error) {
	q, args := r.dialect.SelectWorkloadRevisions(clusterID, k8sNamespace, kind, workload, limit)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []database.WorkloadRevision{}
	for rows.Next() {
		w, err := r.dialect.ScanWorkloadRevision(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (r *codeLocateRepo) DeleteWorkloadRevisionsSeenBefore(ctx context.Context, before time.Time) (int64, error) {
	q, args := r.dialect.DeleteWorkloadRevisionsSeenBefore(before)
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

var _ database.CodeLocateRepository = (*codeLocateRepo)(nil)
