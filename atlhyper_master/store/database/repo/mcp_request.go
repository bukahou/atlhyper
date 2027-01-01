package repo

import (
	"context"
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type mcpRequestRepo struct {
	db      *sql.DB
	dialect database.MCPRequestDialect
}

func newMCPRequestRepo(db *sql.DB, dialect database.MCPRequestDialect) *mcpRequestRepo {
	return &mcpRequestRepo{db: db, dialect: dialect}
}

func (r *mcpRequestRepo) Count(ctx context.Context, now time.Time) (all, expired int, err error) {
	query, args := r.dialect.Count(now)
	err = r.db.QueryRowContext(ctx, query, args...).Scan(&all, &expired)
	return all, expired, err
}

func (r *mcpRequestRepo) DeleteExpired(ctx context.Context, now time.Time) error {
	query, args := r.dialect.DeleteExpired(now)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

var _ database.MCPRequestRepository = (*mcpRequestRepo)(nil)
