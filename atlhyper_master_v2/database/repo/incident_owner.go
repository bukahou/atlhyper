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

func (r *incidentOwnerRepo) Versions(ctx context.Context, ids []string) (map[string]int64, error) {
	out := map[string]int64{}
	if len(ids) == 0 {
		return out, nil
	}
	q, args := r.dialect.SelectVersions(ids)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var v int64
		if err := rows.Scan(&id, &v); err != nil {
			return nil, err
		}
		out[id] = v
	}
	return out, rows.Err()
}

// Change 见接口。第一条语句是写（核对并推进版本），先拿到写锁：之后到提交为止别的连接改不了这起事件的处理人与状态
func (r *incidentOwnerRepo) Change(ctx context.Context, c database.OwnerChange) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q, args := r.dialect.AdvanceVersion(c.IncidentID, c.Expected)
	n, err := execRows(ctx, tx, q, args)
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
	if n, err = execRows(ctx, tx, q, args); err != nil {
		return fmt.Errorf("改处理人: %w", err)
	}
	if n != 1 {
		if c.Owner == nil {
			return database.ErrOwnerAbsent
		}
		return fmt.Errorf("改处理人影响了 %d 行", n)
	}
	q, args = r.insertTimeline(c.Timeline)
	if n, err = execRows(ctx, tx, q, args); err != nil {
		return fmt.Errorf("记时间线: %w", err)
	}
	if n != 1 {
		return database.ErrOwnerTimelineNotWritten
	}
	return tx.Commit()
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

// execRows 执行一条写语句，返回影响的行数
func execRows(ctx context.Context, tx *sql.Tx, q string, args []any) (int64, error) {
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

var _ database.IncidentOwnerRepository = (*incidentOwnerRepo)(nil)
