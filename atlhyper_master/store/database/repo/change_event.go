package repo

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type changeEventRepo struct {
	db      *sql.DB
	dialect database.ChangeEventDialect
}

func newChangeEventRepo(db *sql.DB, dialect database.ChangeEventDialect) *changeEventRepo {
	return &changeEventRepo{db: db, dialect: dialect}
}

func (r *changeEventRepo) InsertBatch(ctx context.Context, events []database.ChangeEvent) error {
	if len(events) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // 提交成功后回滚是空操作
	for _, e := range events {
		query, args := r.dialect.Insert(e)
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return fmt.Errorf("写入变更 %s %s: %w", e.Kind, e.EntityKey, err)
		}
	}
	return tx.Commit()
}

func (r *changeEventRepo) List(ctx context.Context, q database.ChangeEventQuery) ([]database.ChangeEvent, error) {
	query, args := r.dialect.List(q)
	return queryRows(ctx, r.db, r.dialect.ScanRow, query, args...)
}

func (r *changeEventRepo) Count(ctx context.Context, q database.ChangeEventQuery) (int64, error) {
	query, args := r.dialect.Count(q)
	return countRows[int64](ctx, r.db, query, args...)
}

func (r *changeEventRepo) SetReleaseCheck(ctx context.Context, ids []string, check string) error {
	if len(ids) == 0 {
		return nil
	}
	query, args := r.dialect.SetReleaseCheck(ids, check)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *changeEventRepo) LatestByKind(ctx context.Context, clusterID, kind string) (map[string]time.Time, error) {
	query, args := r.dialect.LatestByKind(clusterID, kind)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		var key, at string
		if err := rows.Scan(&key, &at); err != nil {
			return nil, err
		}
		if t, err := time.Parse(time.RFC3339, at); err == nil {
			out[key] = t.UTC()
		}
	}
	return out, rows.Err()
}

func (r *changeEventRepo) DeleteBefore(ctx context.Context, before time.Time) (int64, error) {
	query, args := r.dialect.DeleteBefore(before)
	return execAffected(ctx, r.db, query, args...)
}

var _ database.ChangeEventRepository = (*changeEventRepo)(nil)

func (r *changeEventRepo) AbsorbedCommandIDs(ctx context.Context, clusterID string, commandIDs []string) (map[string]bool, error) {
	if len(commandIDs) == 0 {
		return map[string]bool{}, nil
	}
	query, args := r.dialect.AbsorbedCommandIDs(clusterID, commandIDs)
	return queryMap(ctx, r.db, scanMember[string], query, args...)
}
