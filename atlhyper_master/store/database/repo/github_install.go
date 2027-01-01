package repo

import (
	"context"
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

type gitHubInstallRepo struct {
	db      *sql.DB
	dialect database.GitHubInstallDialect
}

func newGitHubInstallRepo(db *sql.DB, dialect database.GitHubInstallDialect) *gitHubInstallRepo {
	return &gitHubInstallRepo{db: db, dialect: dialect}
}

func (r *gitHubInstallRepo) Upsert(ctx context.Context, inst *database.GitHubInstallation) error {
	query, args := r.dialect.Upsert(inst)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *gitHubInstallRepo) Get(ctx context.Context) (*database.GitHubInstallation, error) {
	query, args := r.dialect.Select()
	return queryRowOrNil(ctx, r.db, r.dialect.ScanRow, query, args...)
}

func (r *gitHubInstallRepo) Delete(ctx context.Context) error {
	query, args := r.dialect.Delete()
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}
