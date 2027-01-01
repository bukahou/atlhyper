package repo

import (
	"context"
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

type machineUpdateRepo struct {
	db      *sql.DB
	dialect database.MachineUpdateDialect
}

func newMachineUpdateRepo(db *sql.DB, dialect database.MachineUpdateDialect) *machineUpdateRepo {
	return &machineUpdateRepo{db: db, dialect: dialect}
}

func (r *machineUpdateRepo) ListLive(ctx context.Context) ([]*database.MachineUpdate, error) {
	query, args := r.dialect.SelectLive()
	return queryNotifyRows(ctx, r.db, r.dialect.ScanRow, query, args...)
}

func (r *machineUpdateRepo) Save(ctx context.Context, rows []*database.MachineUpdate, remove []string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // 提交过的再退回是空操作
	for _, id := range remove {
		query, args := r.dialect.Delete(id)
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return err
		}
	}
	for _, row := range rows {
		query, args := r.dialect.Upsert(row)
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *machineUpdateRepo) ListAuto(ctx context.Context) ([]string, error) {
	query, args := r.dialect.SelectAuto()
	rows, err := queryNotifyRows(ctx, r.db, r.dialect.ScanAuto, query, args...)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(rows))
	for i, row := range rows {
		out[i] = *row
	}
	return out, nil
}

func (r *machineUpdateRepo) SetAuto(ctx context.Context, clusterID string, on bool) error {
	query, args := r.dialect.UpdateAuto(clusterID, on)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

var _ database.MachineUpdateRepository = (*machineUpdateRepo)(nil)
