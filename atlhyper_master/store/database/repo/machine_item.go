package repo

import (
	"context"
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

type machineItemRepo struct {
	db      *sql.DB
	dialect database.MachineItemDialect
}

func newMachineItemRepo(db *sql.DB, dialect database.MachineItemDialect) *machineItemRepo {
	return &machineItemRepo{db: db, dialect: dialect}
}

func (r *machineItemRepo) ListLive(ctx context.Context, kinds ...string) ([]*database.MachineItem, error) {
	query, args := r.dialect.SelectLive(kinds)
	return queryNotifyRows(ctx, r.db, r.dialect.ScanRow, query, args...)
}

func (r *machineItemRepo) Save(ctx context.Context, items []*database.MachineItem) error {
	return r.together(ctx, len(items), func(i int) (string, []any) { return r.dialect.Upsert(items[i]) })
}

func (r *machineItemRepo) Delete(ctx context.Context, refs []database.MachineItemRef) error {
	return r.together(ctx, len(refs), func(i int) (string, []any) { return r.dialect.Delete(refs[i]) })
}

// together n 条语句一起成、一起不成
func (r *machineItemRepo) together(ctx context.Context, n int, statement func(i int) (string, []any)) error {
	if n == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // 提交过的再退回是空操作
	for i := range n {
		query, args := statement(i)
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *machineItemRepo) SetQuiet(ctx context.Context, ref database.MachineItemRef, quiet bool) error {
	query, args := r.dialect.UpdateQuiet(ref, quiet)
	affected, err := execNotifyAffected(ctx, r.db, query, args...)
	if err == nil && affected == 0 {
		err = database.ErrMachineItemNotFound
	}
	return err
}

var _ database.MachineItemRepository = (*machineItemRepo)(nil)
