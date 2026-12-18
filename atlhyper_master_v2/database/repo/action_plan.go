package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type actionPlanRepo struct {
	db      *sql.DB
	dialect database.ActionPlanDialect
}

func newActionPlanRepo(db *sql.DB, dialect database.ActionPlanDialect) *actionPlanRepo {
	return &actionPlanRepo{db: db, dialect: dialect}
}

func (r *actionPlanRepo) Create(ctx context.Context, p *database.ActionPlan, first database.ActionPlanStep) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // 提交成功后回滚是空操作
	q, args := r.dialect.Insert(p)
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return fmt.Errorf("写方案 %s: %w", p.ID, err)
	}
	first.PlanID = p.ID
	q, args = r.dialect.InsertStep(first)
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return fmt.Errorf("写方案 %s 的第一步: %w", p.ID, err)
	}
	return tx.Commit()
}

func (r *actionPlanRepo) Get(ctx context.Context, id string) (*database.ActionPlan, error) {
	q, args := r.dialect.SelectByID(id)
	p, err := r.dialect.ScanPlan(r.db.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return p, err
}

func (r *actionPlanRepo) List(ctx context.Context, query database.ActionPlanQuery) ([]*database.ActionPlan, error) {
	q, args := r.dialect.List(query)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*database.ActionPlan{}
	for rows.Next() {
		p, err := r.dialect.ScanPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *actionPlanRepo) Steps(ctx context.Context, planID string) ([]database.ActionPlanStep, error) {
	q, args := r.dialect.SelectSteps(planID)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []database.ActionPlanStep{}
	for rows.Next() {
		s, err := r.dialect.ScanStep(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *actionPlanRepo) Transition(ctx context.Context, p *database.ActionPlan, from string, step database.ActionPlanStep) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck // 提交成功后回滚是空操作
	return r.transitionIn(ctx, tx, p, from, step)
}

// transitionIn 在 tx 里改状态、追加一步并提交
func (r *actionPlanRepo) transitionIn(ctx context.Context, tx *sql.Tx, p *database.ActionPlan, from string, step database.ActionPlanStep) (bool, error) {
	q, args := r.dialect.UpdateFrom(p, from)
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		if r.dialect.IsTargetBusy(err) {
			return false, fmt.Errorf("改方案 %s 的状态: %w", p.ID, database.ErrActionPlanTargetBusy)
		}
		return false, fmt.Errorf("改方案 %s 的状态: %w", p.ID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n == 0 {
		return false, nil // 状态已经不是 from（别人先改了）
	}
	step.PlanID = p.ID
	q, args = r.dialect.InsertStep(step)
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return false, fmt.Errorf("写方案 %s 的一步: %w", p.ID, err)
	}
	return true, tx.Commit()
}

func (r *actionPlanRepo) TransitionIfReportCurrent(ctx context.Context, p *database.ActionPlan, from string, step database.ActionPlanStep, role string) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck // 提交成功后回滚是空操作
	q, args := r.dialect.NewerReport(p.ReportID, role)
	var newer bool
	if err := tx.QueryRowContext(ctx, q, args...).Scan(&newer); err != nil {
		return false, fmt.Errorf("核对方案 %s 来源的报告: %w", p.ID, err)
	}
	if newer {
		return false, database.ErrActionPlanReportSuperseded
	}
	return r.transitionIn(ctx, tx, p, from, step)
}

func (r *actionPlanRepo) CountActive(ctx context.Context, clusterID, targetKey string, statuses []string) (int, error) {
	if len(statuses) == 0 {
		return 0, nil
	}
	q, args := r.dialect.CountActive(clusterID, targetKey, statuses)
	var n int
	err := r.db.QueryRowContext(ctx, q, args...).Scan(&n)
	return n, err
}

func (r *actionPlanRepo) DeleteDetachedBefore(ctx context.Context, before time.Time, keep []string) (int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck // 提交成功后回滚是空操作
	steps, plans, args := r.dialect.DeleteDetachedBefore(before, keep)
	if _, err := tx.ExecContext(ctx, steps, args...); err != nil {
		return 0, fmt.Errorf("删方案的步骤: %w", err)
	}
	res, err := tx.ExecContext(ctx, plans, args...)
	if err != nil {
		return 0, fmt.Errorf("删方案: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

func (r *actionPlanRepo) StepsBetween(ctx context.Context, q database.ActionPlanStepQuery) ([]database.ActionPlanStepRow, int64, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	rowsQ, countQ, args := r.dialect.StepsBetween(q)
	var total int64
	if err := r.db.QueryRowContext(ctx, countQ, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("数方案步骤: %w", err)
	}
	rows, err := r.db.QueryContext(ctx, rowsQ, append(args, limit)...)
	if err != nil {
		return nil, 0, fmt.Errorf("读方案步骤: %w", err)
	}
	defer rows.Close()
	out := []database.ActionPlanStepRow{}
	for rows.Next() {
		s, err := r.dialect.ScanStepRow(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, s)
	}
	return out, total, rows.Err()
}

func (r *actionPlanRepo) PlanCommandIDs(ctx context.Context, commandIDs []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(commandIDs) == 0 {
		return out, nil
	}
	q, args := r.dialect.SelectPlanCommandIDs(commandIDs)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("查方案下发的指令: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

var _ database.ActionPlanRepository = (*actionPlanRepo)(nil)
