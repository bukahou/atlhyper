package repo

import (
	"context"
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type maintenanceWindowRepo struct {
	db      *sql.DB
	dialect database.MaintenanceWindowDialect
	turns   database.WriteTurnDialect
}

func newMaintenanceWindowRepo(db *sql.DB, dialect database.MaintenanceWindowDialect, turns database.WriteTurnDialect) *maintenanceWindowRepo {
	return &maintenanceWindowRepo{db: db, dialect: dialect, turns: turns}
}

func (r *maintenanceWindowRepo) Create(ctx context.Context, window *database.MaintenanceWindow, limit int) error {
	now := time.Now()
	query, args, err := r.dialect.Insert(window, limit, now)
	if err != nil {
		return err
	}
	result, err := execOneAtATime(ctx, r.db, r.turns, turnMaintenanceWindows, query, args...)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return database.ErrMaintenanceWindowLimitReached
	}
	id, err := result.LastInsertId()
	if err != nil {
		return err
	}
	window.ID = id
	window.CreatedAt = now.UTC().Truncate(time.Second)
	window.UpdatedAt = window.CreatedAt
	return nil
}

func (r *maintenanceWindowRepo) GetByID(ctx context.Context, id int64) (*database.MaintenanceWindow, error) {
	query, args := r.dialect.SelectByID(id)
	window, found, err := queryRow(ctx, r.db, r.dialect.ScanRow, query, args...)
	if err != nil || !found {
		return nil, err
	}
	return window, nil
}

func (r *maintenanceWindowRepo) List(ctx context.Context) ([]*database.MaintenanceWindow, error) {
	query, args := r.dialect.SelectAll()
	return queryRows(ctx, r.db, r.dialect.ScanRow, query, args...)
}

func (r *maintenanceWindowRepo) Update(ctx context.Context, window *database.MaintenanceWindow) error {
	query, args, err := r.dialect.Update(window, time.Now())
	if err != nil {
		return err
	}
	return r.requireOne(ctx, query, args)
}

func (r *maintenanceWindowRepo) Delete(ctx context.Context, id int64) error {
	query, args := r.dialect.Delete(id)
	return r.requireOne(ctx, query, args)
}

func (r *maintenanceWindowRepo) requireOne(ctx context.Context, query string, args []any) error {
	affected, err := execAffected(ctx, r.db, query, args...)
	if err != nil {
		return err
	}
	if affected == 0 {
		return database.ErrMaintenanceWindowNotFound
	}
	return nil
}

var _ database.MaintenanceWindowRepository = (*maintenanceWindowRepo)(nil)
