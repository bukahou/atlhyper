// CommandHistoryRepository 实现
package repo

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/command"
)

type commandRepo struct {
	db       *sql.DB
	dialect  database.CommandDialect
	receipts planReceipts
}

func newCommandRepo(db *sql.DB, dialect database.CommandDialect, receipts planReceipts) *commandRepo {
	return &commandRepo{db: db, dialect: dialect, receipts: receipts}
}

// awaitingResult 还没有结论、能被执行结果写入的状态；其余是最终结论，不再改写
var awaitingResult = []string{command.StatusPending, command.StatusRunning, command.StatusUnknown}

func (r *commandRepo) RecordResult(ctx context.Context, rec database.ResultRecord) (database.ResultOutcome, error) {
	row, err := r.GetByCommandID(ctx, rec.CommandID)
	switch {
	case err != nil:
		return database.ResultNoRecord, fmt.Errorf("读指令历史 %s: %w", rec.CommandID, err)
	case row == nil:
		return database.ResultNoRecord, nil
	case rec.Reporter != "" && row.ClusterID != "" && row.ClusterID != rec.Reporter:
		return database.ResultNotOwned, nil
	}
	row.Status, row.Result, row.ErrorMessage, row.FinishedAt = rec.Status, rec.ResultJSON, rec.ErrorMessage, &rec.At
	if row.StartedAt == nil {
		row.StartedAt = &rec.At
	}
	row.DurationMs = rec.At.Sub(row.CreatedAt).Milliseconds()

	// 与方案写结论排出先后：各写各的那一行再去读对方的，两个同时做会都没看到
	return oneAtATimeWith(ctx, r.db, r.receipts.turns, turnActionPlans, func(tx *sql.Tx) (database.ResultOutcome, bool, error) {
		// 第一条是写：先拿到写锁再读（见 authSessionRepo.UseRefreshToken）
		q, args := r.dialect.UpdateFrom(row, awaitingResult)
		stored, err := execChanged(ctx, tx, q, args...)
		if err != nil {
			return database.ResultNoRecord, false, fmt.Errorf("更新指令历史 %s: %w", rec.CommandID, err)
		}
		outcome := database.ResultStored
		if !stored {
			if outcome, err = r.keepIfContrary(ctx, tx, rec); err != nil || outcome == database.ResultDuplicate {
				return outcome, false, err
			}
		}
		if rec.Status != command.StatusUnknown && rec.Note != nil {
			plan, err := r.receipts.planOf(ctx, tx, rec.CommandID)
			if err != nil {
				return database.ResultNoRecord, false, fmt.Errorf("按指令找方案: %w", err)
			}
			if plan != nil {
				steps, err := r.receipts.steps(ctx, tx, plan.ID)
				if err != nil {
					return database.ResultNoRecord, false, fmt.Errorf("读方案 %s 的步骤: %w", plan.ID, err)
				}
				got := database.PlanReceipt{Plan: plan, Steps: steps, CommandID: rec.CommandID, Success: rec.Status == command.StatusSuccess, Conflict: outcome == database.ResultConflict}
				if err := r.receipts.noteOn(ctx, tx, rec.Note, got, rec.At); err != nil {
					return database.ResultNoRecord, false, err
				}
			}
		}
		return outcome, true, nil
	})
}

// keepIfContrary 历史里已有结论：与这一份相反（成与败，或已撤回 / 没取走却报了成功）的另外留下，只留第一份；其余当作重复
func (r *commandRepo) keepIfContrary(ctx context.Context, tx *sql.Tx, rec database.ResultRecord) (database.ResultOutcome, error) {
	now, err := r.receipts.command(ctx, tx, rec.CommandID)
	if err != nil || now == nil {
		return database.ResultDuplicate, err
	}
	success := rec.Status == command.StatusSuccess
	contrary := success && now.Status != command.StatusSuccess || rec.Status == command.StatusFailed && now.Status == command.StatusSuccess
	if !contrary {
		return database.ResultDuplicate, nil
	}
	q, args := r.dialect.KeepConflict(rec.CommandID, rec.ResultJSON, rec.At)
	kept, err := execChanged(ctx, tx, q, args...)
	if err != nil || !kept {
		return database.ResultDuplicate, err
	}
	return database.ResultConflict, nil
}

func (r *commandRepo) Create(ctx context.Context, cmd *database.CommandHistory) error {
	query, args := r.dialect.Insert(cmd)
	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	id, _ := result.LastInsertId()
	cmd.ID = id
	return nil
}

func (r *commandRepo) UpdateFrom(ctx context.Context, cmd *database.CommandHistory, from ...string) (bool, error) {
	query, args := r.dialect.UpdateFrom(cmd, from)
	return execChanged(ctx, r.db, query, args...)
}

func (r *commandRepo) Claim(ctx context.Context, cmdID string, at time.Time) (database.CommandClaim, error) {
	query, args := r.dialect.Claim(cmdID, at)
	won, err := execChanged(ctx, r.db, query, args...)
	if err != nil {
		return database.CommandClaimLost, err
	}
	if won {
		return database.CommandClaimed, nil
	}
	row, err := r.GetByCommandID(ctx, cmdID)
	switch {
	case err != nil:
		return database.CommandClaimLost, err
	case row == nil:
		return database.CommandClaimNoRecord, nil
	}
	return database.CommandClaimLost, nil
}

func (r *commandRepo) Revoke(ctx context.Context, cmdID, reason string, at time.Time) (bool, error) {
	query, args := r.dialect.Revoke(cmdID, reason, at)
	return execChanged(ctx, r.db, query, args...)
}

func (r *commandRepo) GetByCommandID(ctx context.Context, cmdID string) (*database.CommandHistory, error) {
	query, args := r.dialect.SelectByCommandID(cmdID)
	return r.queryOne(ctx, query, args...)
}

func (r *commandRepo) List(ctx context.Context, opts database.CommandQueryOpts) ([]*database.CommandHistory, error) {
	query, args := r.dialect.SelectWithOpts(opts)
	return r.queryAll(ctx, query, args...)
}

func (r *commandRepo) DeleteBefore(ctx context.Context, before time.Time, keepPlanStatuses []string) (int64, error) {
	query, args := r.dialect.DeleteBefore(before, keepPlanStatuses)
	return execAffected(ctx, r.db, query, args...)
}

func (r *commandRepo) Count(ctx context.Context, opts database.CommandQueryOpts) (int64, error) {
	query, args := r.dialect.CountWithOpts(opts)
	var count int64
	err := r.db.QueryRowContext(ctx, query, args...).Scan(&count)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (r *commandRepo) queryOne(ctx context.Context, query string, args ...any) (*database.CommandHistory, error) {
	return queryRowOrNil(ctx, r.db, r.dialect.ScanRow, query, args...)
}

func (r *commandRepo) queryAll(ctx context.Context, query string, args ...any) ([]*database.CommandHistory, error) {
	return queryRowsOrNil(ctx, r.db, r.dialect.ScanRow, query, args...)
}
