package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"AtlHyper/atlhyper_master/store/database"
)

type incidentOwnerRepo struct {
	db      *sql.DB
	dialect database.IncidentOwnerDialect
	turns   database.WriteTurnDialect
	// insertTimeline 事件时间线的插入语句（与事件仓库同一个方言），改处理人时在同一个事务里写
	insertTimeline func(entry *database.AIOpsIncidentTimeline) (string, []any)
}

func newIncidentOwnerRepo(db *sql.DB, dialect database.IncidentOwnerDialect, turns database.WriteTurnDialect, insertTimeline func(*database.AIOpsIncidentTimeline) (string, []any)) *incidentOwnerRepo {
	return &incidentOwnerRepo{db: db, dialect: dialect, turns: turns, insertTimeline: insertTimeline}
}

func (r *incidentOwnerRepo) Get(ctx context.Context, id string) (*database.IncidentOwner, error) {
	q, args := r.dialect.Select(id)
	o, err := r.dialect.ScanRow(r.db.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return o, err
}

func (r *incidentOwnerRepo) Ownerships(ctx context.Context, ids []string) (map[string]database.IncidentOwnership, error) {
	if len(ids) == 0 {
		return map[string]database.IncidentOwnership{}, nil
	}
	q, args := r.dialect.SelectOwnerships(ids)
	scan := func(rows *sql.Rows) (string, database.IncidentOwnership, error) { return r.dialect.ScanOwnership(rows) }
	return queryMap(ctx, r.db, scan, q, args...)
}

// Change 见接口。第一条语句是写（核对并推进版本），先拿到写锁：之后到提交为止别的连接改不了这起事件的处理人与状态
func (r *incidentOwnerRepo) Change(ctx context.Context, c database.OwnerChange) error {
	return oneAtATime(ctx, r.db, r.turns, turnIncidentOwners, func(tx *sql.Tx) error { return r.change(ctx, tx, c) })
}

func (r *incidentOwnerRepo) change(ctx context.Context, tx *sql.Tx, c database.OwnerChange) error {
	q, args := r.dialect.AdvanceVersion(c.IncidentID, c.Expected)
	n, err := execAffected(ctx, tx, q, args...)
	if err != nil {
		return fmt.Errorf("核对处理人版本: %w", err)
	}
	if n != 1 {
		return r.whyNotAdvanced(ctx, tx, c.IncidentID)
	}
	if c.Owner != nil {
		q, args = r.dialect.Upsert(c.Owner)
	} else {
		q, args = r.dialect.Delete(c.IncidentID)
	}
	if n, err = execAffected(ctx, tx, q, args...); err != nil {
		return fmt.Errorf("改处理人: %w", err)
	}
	if n == 0 { // 按主键改，改到的只会是一行；换掉已有的处理人时 MySQL 报 2
		if c.Owner == nil {
			return database.ErrOwnerAbsent
		}
		return fmt.Errorf("改处理人没有改到任何一行")
	}
	q, args = r.insertTimeline(c.Timeline)
	if n, err = execAffected(ctx, tx, q, args...); err != nil {
		return fmt.Errorf("记时间线: %w", err)
	}
	if n != 1 {
		return database.ErrOwnerTimelineNotWritten
	}
	return nil
}

// whyNotAdvanced 版本没能前进的原因（在同一个事务里读，与核对时看到的是同一份）
func (r *incidentOwnerRepo) whyNotAdvanced(ctx context.Context, tx *sql.Tx, incidentID string) error {
	q, args := r.dialect.SelectIncidentState(incidentID)
	var state string
	switch err := tx.QueryRowContext(ctx, q, args...).Scan(&state); {
	case errors.Is(err, sql.ErrNoRows):
		return database.ErrOwnerIncidentMissing
	case err != nil:
		return fmt.Errorf("读事件状态: %w", err)
	case !r.dialect.IncidentActive(state):
		return database.ErrOwnerIncidentInactive
	default:
		return database.ErrOwnerVersionChanged
	}
}

var _ database.IncidentOwnerRepository = (*incidentOwnerRepo)(nil)
