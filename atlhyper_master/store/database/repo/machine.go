package repo

import (
	"context"
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// keptSilences 每台机器留最近几次没有声音的记录：一天关两次机的也够看几周
const keptSilences = 50

type machineRepo struct {
	db      *sql.DB
	dialect database.MachineDialect
	turns   database.WriteTurnDialect
}

func newMachineRepo(db *sql.DB, dialect database.MachineDialect, turns database.WriteTurnDialect) *machineRepo {
	return &machineRepo{db: db, dialect: dialect, turns: turns}
}

func (r *machineRepo) Create(ctx context.Context, m *database.Machine, limit int) error {
	query, args := r.dialect.Insert(m, limit)
	written, err := execOneAtATime(ctx, r.db, r.turns, turnMachines, query, args...)
	if err != nil {
		return err
	}
	if affected, err := written.RowsAffected(); err != nil || affected > 0 {
		return err
	}
	// 没写进去：重名，或到上限了
	var same int
	query, args = r.dialect.CountByName(m.ClusterID, m.Name)
	if err := r.db.QueryRowContext(ctx, query, args...).Scan(&same); err != nil {
		return err
	}
	if same > 0 {
		return database.ErrMachineExists
	}
	return database.ErrMachineLimitReached
}

func (r *machineRepo) ListLive(ctx context.Context) ([]*database.Machine, error) {
	query, args := r.dialect.SelectLive()
	return queryRows(ctx, r.db, r.dialect.ScanRow, query, args...)
}

func (r *machineRepo) SetSometimesOff(ctx context.Context, id string, sometimesOff bool) error {
	return r.requireOne(ctx)(r.dialect.UpdateSometimesOff(id, sometimesOff))
}

func (r *machineRepo) SetCollect(ctx context.Context, id, collect string) error {
	return r.requireOne(ctx)(r.dialect.UpdateCollect(id, collect))
}

func (r *machineRepo) SetInstalled(ctx context.Context, id, installed string) error {
	return r.requireOne(ctx)(r.dialect.UpdateInstalled(id, installed))
}

func (r *machineRepo) SetToken(ctx context.Context, id, tokenHash string, issuedAt time.Time) error {
	return r.requireOne(ctx)(r.dialect.UpdateToken(id, tokenHash, issuedAt))
}

func (r *machineRepo) Revoke(ctx context.Context, id string, at time.Time) error {
	return r.requireOne(ctx)(r.dialect.Revoke(id, at))
}

func (r *machineRepo) requireOne(ctx context.Context) func(query string, args []any) error {
	return func(query string, args []any) error {
		affected, err := execAffected(ctx, r.db, query, args...)
		if err == nil && affected == 0 {
			err = database.ErrMachineNotFound
		}
		return err
	}
}

func (r *machineRepo) NoteSeen(ctx context.Context, id string, at time.Time) error {
	query, args := r.dialect.UpdateSeen(id, at)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *machineRepo) BeginSilence(ctx context.Context, machineID, leadID string, startedAt time.Time) error {
	return oneAtATime(ctx, r.db, r.turns, turnMachineSilences, func(tx *sql.Tx) error {
		query, args := r.dialect.InsertSilence(machineID, leadID, startedAt)
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return err
		}
		query, args = r.dialect.TrimSilences(machineID, keptSilences)
		_, err := tx.ExecContext(ctx, query, args...)
		return err
	})
}

func (r *machineRepo) EndSilence(ctx context.Context, machineID string, endedAt time.Time) error {
	query, args := r.dialect.CloseSilence(machineID, endedAt)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *machineRepo) ListSilences(ctx context.Context, machineID string, limit int) ([]database.MachineSilence, error) {
	query, args := r.dialect.SelectSilences(machineID, limit)
	rows, err := queryRows(ctx, r.db, r.dialect.ScanSilence, query, args...)
	if err != nil {
		return nil, err
	}
	out := make([]database.MachineSilence, len(rows))
	for i, row := range rows {
		out[i] = *row
	}
	return out, nil
}

var _ database.MachineRepository = (*machineRepo)(nil)
