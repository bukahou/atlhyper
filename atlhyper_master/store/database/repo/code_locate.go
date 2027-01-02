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
	return queryRows(ctx, r.db, perRow(r.dialect.ScanImageMeta), q, args...)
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
	return inTransaction(ctx, r.db, func(tx *sql.Tx) error {
		for _, w := range rows {
			q, args := r.dialect.UpsertWorkloadRevision(w)
			if _, err := tx.ExecContext(ctx, q, args...); err != nil {
				return fmt.Errorf("写版本历史 %s/%s/%s/%s: %w", w.ClusterID, w.K8sNamespace, w.Workload, w.Container, err)
			}
		}
		return nil
	})
}

func (r *codeLocateRepo) ListWorkloadRevisions(ctx context.Context, clusterID, k8sNamespace, kind, workload string, limit int) ([]database.WorkloadRevision, error) {
	q, args := r.dialect.SelectWorkloadRevisions(clusterID, k8sNamespace, kind, workload, limit)
	return queryRows(ctx, r.db, perRow(r.dialect.ScanWorkloadRevision), q, args...)
}

func (r *codeLocateRepo) DeleteWorkloadRevisionsSeenBefore(ctx context.Context, before time.Time) (int64, error) {
	q, args := r.dialect.DeleteWorkloadRevisionsSeenBefore(before)
	return execAffected(ctx, r.db, q, args...)
}

var _ database.CodeLocateRepository = (*codeLocateRepo)(nil)
