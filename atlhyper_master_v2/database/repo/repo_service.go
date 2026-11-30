package repo

import (
	"context"
	"database/sql"
	"fmt"

	"AtlHyper/atlhyper_master_v2/database"
)

type repoServiceRepo struct {
	db      *sql.DB
	dialect database.RepoServiceDialect
}

func newRepoServiceRepo(db *sql.DB, dialect database.RepoServiceDialect) *repoServiceRepo {
	return &repoServiceRepo{db: db, dialect: dialect}
}

func (r *repoServiceRepo) List(ctx context.Context) ([]database.RepoService, error) {
	query, args := r.dialect.SelectAll()
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []database.RepoService{}
	for rows.Next() {
		s, err := r.dialect.ScanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *repoServiceRepo) Replace(ctx context.Context, repo string, services []database.RepoService) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // 提交成功后回滚是空操作

	query, args := r.dialect.DeleteByRepo(repo)
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("清掉旧的对应: %w", err)
	}
	for _, s := range services {
		s.Repo = repo
		query, args := r.dialect.Insert(s)
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return fmt.Errorf("写入对应 %s/%s: %w", s.Namespace, s.Service, err)
		}
	}
	return tx.Commit()
}

var _ database.RepoServiceRepository = (*repoServiceRepo)(nil)
