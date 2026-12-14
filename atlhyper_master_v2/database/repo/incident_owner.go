package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"AtlHyper/atlhyper_master_v2/database"
)

type incidentOwnerRepo struct {
	db      *sql.DB
	dialect database.IncidentOwnerDialect
	// insertTimeline 事件时间线的插入语句（与事件仓库同一个方言），改处理人时在同一个事务里写
	insertTimeline func(entry *database.AIOpsIncidentTimeline) (string, []any)
}

func newIncidentOwnerRepo(db *sql.DB, dialect database.IncidentOwnerDialect, insertTimeline func(*database.AIOpsIncidentTimeline) (string, []any)) *incidentOwnerRepo {
	return &incidentOwnerRepo{db: db, dialect: dialect, insertTimeline: insertTimeline}
}

func (r *incidentOwnerRepo) Get(ctx context.Context, id string) (*database.IncidentOwner, error) {
	q, args := r.dialect.Select(id)
	o, err := r.dialect.ScanRow(r.db.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return o, err
}

func (r *incidentOwnerRepo) GetMany(ctx context.Context, ids []string) (map[string]*database.IncidentOwner, error) {
	out := map[string]*database.IncidentOwner{}
	if len(ids) == 0 {
		return out, nil
	}
	q, args := r.dialect.SelectMany(ids)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		o, err := r.dialect.ScanRow(rows)
		if err != nil {
			return nil, err
		}
		out[o.IncidentID] = o
	}
	return out, rows.Err()
}

func (r *incidentOwnerRepo) Set(ctx context.Context, o *database.IncidentOwner) error {
	q, args := r.dialect.Upsert(o)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

func (r *incidentOwnerRepo) Delete(ctx context.Context, id string) error {
	q, args := r.dialect.Delete(id)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

func (r *incidentOwnerRepo) SetWithTimeline(ctx context.Context, o *database.IncidentOwner, entry *database.AIOpsIncidentTimeline) error {
	q, args := r.dialect.Upsert(o)
	return r.withTimeline(ctx, q, args, entry)
}

func (r *incidentOwnerRepo) DeleteWithTimeline(ctx context.Context, id string, entry *database.AIOpsIncidentTimeline) error {
	q, args := r.dialect.Delete(id)
	return r.withTimeline(ctx, q, args, entry)
}

// withTimeline 处理人的一条语句 + 一条时间线，同一个事务提交；任一条失败都回滚
func (r *incidentOwnerRepo) withTimeline(ctx context.Context, q string, args []any, entry *database.AIOpsIncidentTimeline) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return fmt.Errorf("改处理人: %w", err)
	}
	tq, targs := r.insertTimeline(entry)
	if _, err := tx.ExecContext(ctx, tq, targs...); err != nil {
		return fmt.Errorf("记时间线: %w", err)
	}
	return tx.Commit()
}

var _ database.IncidentOwnerRepository = (*incidentOwnerRepo)(nil)
